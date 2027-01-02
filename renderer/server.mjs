import http from 'node:http';
import dns from 'node:dns';
import fs from 'node:fs';
import net from 'node:net';
import { chromium } from 'playwright-core';

const PORT = Number.parseInt(process.env.PORT || '8095', 10);
const HOST = process.env.HOST || '0.0.0.0';

const MAX_BODY_BYTES = 16 * 1024;
const MAX_JSON_RESPONSE_BYTES = 2 * 1024 * 1024;
const MAX_IFRAME_HTML_BYTES = 512 * 1024;
const MAX_EXTRACTED_CHARS = 120000;
const MIN_CONTENT_CHARS = 80;

const MAX_CONCURRENT_RENDERS = 2;
const MAX_QUEUE_LENGTH = 4;
const QUEUE_TIMEOUT_MS = 5000;

const NAVIGATION_TIMEOUT_MS = 12000;
const NETWORK_IDLE_TIMEOUT_MS = 8000;
const CONTENT_WAIT_TIMEOUT_MS = 3000;
const EVALUATE_TIMEOUT_MS = 5000;
const PENDING_JSON_WAIT_MS = 800;

const MANUAL_LOGIN_REASON = '该分享页需要登录或人机校验，无法自动提取正文';
const MANUAL_INSUFFICIENT_REASON = '页面完成前端渲染后仍未提取到公开对话正文';

const DOCKER_SERVICE_HOSTNAMES = new Set([
  'go-api',
  'postgres',
  'redis',
  'frontend',
  'go-sandbox',
  'nginx',
  'link-renderer'
]);

const BLOCKED_HOSTNAMES = new Set([
  'localhost',
  'localhost.localdomain',
  'ip6-localhost',
  'ip6-loopback',
  'metadata.google.internal',
  'metadata.goog',
  'instance-data',
  ...DOCKER_SERVICE_HOSTNAMES
]);

const CONVERSATION_KEYS = new Set(['messages', 'mapping', 'chat_messages', 'turns', 'conversation']);

const ROLE_LABELS = {
  user: '用户',
  human: '用户',
  assistant: '助手',
  ai: '助手',
  bot: '助手',
  model: '助手',
  system: '系统',
  tool: '工具',
  function: '工具'
};

const CHROMIUM_CANDIDATES = [
  process.env.CHROMIUM_PATH,
  '/usr/bin/chromium-browser',
  '/usr/bin/chromium',
  '/usr/bin/google-chrome',
  '/usr/bin/google-chrome-stable'
].filter(Boolean);

function normalizeHostname(hostname) {
  let value = String(hostname || '').trim().toLowerCase();
  if (value.startsWith('[') && value.endsWith(']')) {
    value = value.slice(1, -1);
  }
  while (value.endsWith('.')) {
    value = value.slice(0, -1);
  }
  return value;
}

function isBlockedHostname(hostname) {
  if (!hostname) return true;
  if (BLOCKED_HOSTNAMES.has(hostname)) return true;
  if (hostname === 'local') return true;
  if (hostname.endsWith('.local')) return true;
  if (hostname.endsWith('.localhost')) return true;
  if (hostname.endsWith('.internal')) return true;
  return false;
}

function isIpLiteral(hostname) {
  return net.isIPv4(hostname) || net.isIPv6(hostname);
}

function ipv4ToBytes(address) {
  const parts = address.split('.');
  if (parts.length !== 4) return null;
  const bytes = new Array(4);
  for (let i = 0; i < 4; i += 1) {
    if (!/^\d{1,3}$/.test(parts[i])) return null;
    const value = Number.parseInt(parts[i], 10);
    if (value < 0 || value > 255) return null;
    bytes[i] = value;
  }
  return bytes;
}

function ipv6ToBytes(input) {
  let address = String(input || '').toLowerCase();
  const zoneIndex = address.indexOf('%');
  if (zoneIndex !== -1) address = address.slice(0, zoneIndex);
  if (!address.includes(':')) return null;

  const lastColon = address.lastIndexOf(':');
  const tailCandidate = address.slice(lastColon + 1);
  if (tailCandidate.includes('.')) {
    if (!net.isIPv4(tailCandidate)) return null;
    const v4 = ipv4ToBytes(tailCandidate);
    if (!v4) return null;
    const high = ((v4[0] << 8) | v4[1]).toString(16);
    const low = ((v4[2] << 8) | v4[3]).toString(16);
    address = `${address.slice(0, lastColon + 1)}${high}:${low}`;
  }

  const doubleColon = address.indexOf('::');
  let headParts;
  let tailParts;
  if (doubleColon !== -1) {
    if (address.indexOf('::', doubleColon + 2) !== -1) return null;
    const left = address.slice(0, doubleColon);
    const right = address.slice(doubleColon + 2);
    headParts = left ? left.split(':') : [];
    tailParts = right ? right.split(':') : [];
    if (headParts.length + tailParts.length > 7) return null;
  } else {
    headParts = address.split(':');
    tailParts = [];
    if (headParts.length !== 8) return null;
  }

  const parseGroup = (group) => {
    if (!/^[0-9a-f]{1,4}$/.test(group)) return null;
    return Number.parseInt(group, 16);
  };

  const headGroups = [];
  for (const part of headParts) {
    const group = parseGroup(part);
    if (group === null) return null;
    headGroups.push(group);
  }
  const tailGroups = [];
  for (const part of tailParts) {
    const group = parseGroup(part);
    if (group === null) return null;
    tailGroups.push(group);
  }

  const missing = 8 - (headGroups.length + tailGroups.length);
  if (doubleColon === -1 && missing !== 0) return null;
  if (doubleColon !== -1 && missing < 0) return null;

  const groups = [...headGroups, ...new Array(missing).fill(0), ...tailGroups];
  if (groups.length !== 8) return null;

  const bytes = new Array(16);
  for (let i = 0; i < 8; i += 1) {
    bytes[i * 2] = (groups[i] >> 8) & 0xff;
    bytes[i * 2 + 1] = groups[i] & 0xff;
  }
  return bytes;
}

function isPublicIPv4Bytes(bytes) {
  if (!bytes) return false;
  const [a, b, c] = bytes;
  if (a === 0) return false;
  if (a === 10) return false;
  if (a === 100 && b >= 64 && b <= 127) return false;
  if (a === 127) return false;
  if (a === 169 && b === 254) return false;
  if (a === 172 && b >= 16 && b <= 31) return false;
  if (a === 192 && b === 168) return false;
  if (a === 192 && b === 0 && (c === 0 || c === 2)) return false;
  if (a === 192 && b === 88 && c === 99) return false;
  if (a === 198 && (b === 18 || b === 19 || (b === 51 && c === 100))) return false;
  if (a === 203 && b === 0 && c === 113) return false;
  if (a >= 224) return false;
  return true;
}

function allZero(bytes, start, end) {
  for (let i = start; i < end; i += 1) {
    if (bytes[i] !== 0) return false;
  }
  return true;
}

function isPublicIPv6Bytes(bytes) {
  if (!bytes || bytes.length !== 16) return false;

  // IPv4-mapped (::ffff:a.b.c.d) and IPv4-compatible (::a.b.c.d) forms.
  if (allZero(bytes, 0, 10) && bytes[10] === 0xff && bytes[11] === 0xff) {
    return isPublicIPv4Bytes(bytes.slice(12));
  }
  if (allZero(bytes, 0, 12)) return false;

  // NAT64 well-known prefix 64:ff9b::/96.
  if (
    bytes[0] === 0x00 &&
    bytes[1] === 0x64 &&
    bytes[2] === 0xff &&
    bytes[3] === 0x9b &&
    allZero(bytes, 4, 12)
  ) {
    return isPublicIPv4Bytes(bytes.slice(12));
  }

  // Discard-only 100::/64.
  if (bytes[0] === 0x01 && bytes[1] === 0x00 && allZero(bytes, 2, 8)) return false;
  // Unique local fc00::/7.
  if ((bytes[0] & 0xfe) === 0xfc) return false;
  // Link-local fe80::/10 and deprecated site-local fec0::/10.
  if (bytes[0] === 0xfe && (bytes[1] & 0xc0) >= 0x80) return false;
  // Multicast ff00::/8.
  if (bytes[0] === 0xff) return false;
  // Documentation 2001:db8::/32.
  if (bytes[0] === 0x20 && bytes[1] === 0x01 && bytes[2] === 0x0d && bytes[3] === 0xb8) return false;
  // Teredo 2001:0::/32.
  if (bytes[0] === 0x20 && bytes[1] === 0x01 && bytes[2] === 0x00 && bytes[3] === 0x00) return false;
  // 6to4 2002::/16.
  if (bytes[0] === 0x20 && bytes[1] === 0x02) return false;
  // Benchmarking 2001:2::/48.
  if (
    bytes[0] === 0x20 &&
    bytes[1] === 0x01 &&
    bytes[2] === 0x00 &&
    bytes[3] === 0x02 &&
    bytes[4] === 0x00 &&
    bytes[5] === 0x00
  ) {
    return false;
  }
  return true;
}

function isPublicIpAddress(address) {
  const value = String(address || '').trim();
  if (net.isIPv4(value)) {
    return isPublicIPv4Bytes(ipv4ToBytes(value));
  }
  if (net.isIPv6(value)) {
    return isPublicIPv6Bytes(ipv6ToBytes(value));
  }
  return false;
}

async function validateTargetUrl(rawUrl) {
  if (typeof rawUrl !== 'string') {
    return { ok: false, statusCode: 400, error: 'invalid_url', message: 'url must be a string' };
  }
  const trimmed = rawUrl.trim();
  if (!trimmed || trimmed.length > 4096) {
    return { ok: false, statusCode: 400, error: 'invalid_url', message: 'url is empty or too long' };
  }

  let parsed;
  try {
    parsed = new URL(trimmed);
  } catch {
    return { ok: false, statusCode: 400, error: 'invalid_url', message: 'url is malformed' };
  }

  if (parsed.protocol !== 'https:') {
    return { ok: false, statusCode: 400, error: 'invalid_url', message: 'only https urls are allowed' };
  }
  if (parsed.username || parsed.password) {
    return { ok: false, statusCode: 400, error: 'invalid_url', message: 'url must not contain userinfo' };
  }
  if (parsed.port && parsed.port !== '443') {
    return { ok: false, statusCode: 400, error: 'invalid_url', message: 'only the standard https port is allowed' };
  }

  const hostname = normalizeHostname(parsed.hostname);
  if (!hostname) {
    return { ok: false, statusCode: 400, error: 'invalid_url', message: 'url hostname is missing' };
  }
  if (isBlockedHostname(hostname)) {
    return { ok: false, statusCode: 400, error: 'blocked_address', message: 'target host is not allowed' };
  }

  if (isIpLiteral(hostname)) {
    if (!isPublicIpAddress(hostname)) {
      return { ok: false, statusCode: 400, error: 'blocked_address', message: 'target ip is not a public unicast address' };
    }
    return { ok: true, url: parsed.toString(), hostname };
  }

  let records;
  try {
    records = await dns.promises.lookup(hostname, { all: true, verbatim: true });
  } catch {
    return { ok: false, statusCode: 400, error: 'dns_failed', message: 'failed to resolve target hostname' };
  }
  if (!Array.isArray(records) || records.length === 0) {
    return { ok: false, statusCode: 400, error: 'dns_failed', message: 'target hostname resolved to no addresses' };
  }
  for (const record of records) {
    if (!isPublicIpAddress(record && record.address)) {
      return {
        ok: false,
        statusCode: 400,
        error: 'blocked_address',
        message: 'target host resolves to a non-public address'
      };
    }
  }
  return { ok: true, url: parsed.toString(), hostname };
}

let activeRenders = 0;
const renderWaiters = [];

function acquireRenderSlot() {
  if (activeRenders < MAX_CONCURRENT_RENDERS) {
    activeRenders += 1;
    return Promise.resolve(true);
  }
  if (renderWaiters.length >= MAX_QUEUE_LENGTH) {
    return Promise.resolve(false);
  }
  return new Promise((resolve) => {
    const waiter = { resolve, timer: null };
    waiter.timer = setTimeout(() => {
      const index = renderWaiters.indexOf(waiter);
      if (index !== -1) renderWaiters.splice(index, 1);
      resolve(false);
    }, QUEUE_TIMEOUT_MS);
    renderWaiters.push(waiter);
  });
}

function releaseRenderSlot() {
  activeRenders = Math.max(0, activeRenders - 1);
  while (activeRenders < MAX_CONCURRENT_RENDERS && renderWaiters.length > 0) {
    const waiter = renderWaiters.shift();
    if (!waiter) break;
    clearTimeout(waiter.timer);
    activeRenders += 1;
    waiter.resolve(true);
  }
}

function resolveChromiumExecutable() {
  for (const candidate of CHROMIUM_CANDIDATES) {
    try {
      if (fs.existsSync(candidate)) return candidate;
    } catch {
      // Ignore unreadable candidate paths.
    }
  }
  return undefined;
}

let browserInstance = null;
let browserLaunchPromise = null;

async function getBrowser() {
  if (browserInstance && browserInstance.isConnected()) return browserInstance;
  if (!browserLaunchPromise) {
    const executablePath = resolveChromiumExecutable();
    const launchOptions = {
      headless: true,
      args: ['--no-sandbox', '--disable-setuid-sandbox', '--disable-dev-shm-usage', '--disable-gpu']
    };
    if (executablePath) launchOptions.executablePath = executablePath;
    browserLaunchPromise = chromium
      .launch(launchOptions)
      .then((browser) => {
        browserInstance = browser;
        browser.on('disconnected', () => {
          if (browserInstance === browser) browserInstance = null;
        });
        return browser;
      })
      .finally(() => {
        browserLaunchPromise = null;
      });
  }
  return browserLaunchPromise;
}

function findKeyCaseInsensitive(object, targetKey) {
  if (!object || typeof object !== 'object' || Array.isArray(object)) return undefined;
  const entries = Object.entries(object);
  for (const [key, value] of entries) {
    if (key.toLowerCase() === targetKey) return value;
  }
  return undefined;
}

function extractReadableValue(value, depth = 0) {
  if (depth > 6 || value === null || value === undefined) return '';
  if (typeof value === 'string') return value.trim();
  if (typeof value === 'number' || typeof value === 'boolean') return '';
  if (Array.isArray(value)) {
    const parts = [];
    for (const item of value.slice(0, 200)) {
      if (item && typeof item === 'object') {
        const type = typeof item.type === 'string' ? item.type.toLowerCase() : '';
        if (typeof item.text === 'string' && item.text.trim() && (type === '' || type === 'text' || type === 'input_text' || type === 'output_text' || type === 'text_delta')) {
          parts.push(item.text.trim());
          continue;
        }
        if (typeof item.content === 'string' && item.content.trim()) {
          parts.push(item.content.trim());
          continue;
        }
        if (type === 'image_url' || type === 'image' || type === 'input_image' || type === 'audio' || type === 'tool_use' || type === 'tool_result') {
          continue;
        }
      }
      const text = extractReadableValue(item, depth + 1);
      if (text) parts.push(text);
    }
    return parts.join('\n').trim();
  }
  if (typeof value === 'object') {
    for (const key of ['text', 'value', 'content', 'parts', 'body', 'message']) {
      if (value[key] !== undefined && value[key] !== null) {
        const text = extractReadableValue(value[key], depth + 1);
        if (text) return text;
      }
    }
    return '';
  }
  return '';
}

function formatRole(role) {
  const raw = String(role || '').trim();
  if (!raw) return '';
  const label = ROLE_LABELS[raw.toLowerCase()];
  return label || raw.slice(0, 24);
}

function firstString(values) {
  for (const value of values) {
    if (typeof value === 'string' && value.trim()) return value.trim();
  }
  return '';
}

function formatConversationItem(item, depth = 0) {
  if (depth > 5 || item === null || item === undefined) return '';
  if (typeof item === 'string') return item.trim();
  if (typeof item === 'number' || typeof item === 'boolean') return '';
  if (Array.isArray(item)) {
    return item
      .map((entry) => formatConversationItem(entry, depth + 1))
      .filter(Boolean)
      .join('\n')
      .trim();
  }
  if (typeof item !== 'object') return '';

  const author = item.author && typeof item.author === 'object' ? item.author : null;
  const roleRaw = firstString([
    item.role,
    author ? author.role : '',
    item.sender,
    item.speaker,
    item.actor,
    item.from,
    item.role_name
  ]);
  const role = roleRaw ? formatRole(roleRaw) : '';

  let content = '';
  for (const key of ['content', 'parts', 'text', 'message', 'value', 'body', 'msg', 'output', 'response', 'answer', 'prompt', 'input', 'question', 'markdown']) {
    const raw = item[key];
    if (raw === undefined || raw === null || raw === '') continue;
    const extracted = extractReadableValue(raw, depth + 1);
    if (extracted) {
      content = extracted;
      break;
    }
  }

  if (!content) {
    const pairedPieces = [];
    for (const key of ['user', 'assistant', 'human', 'ai', 'model', 'prompt', 'response', 'question', 'answer', 'input', 'output']) {
      const raw = item[key];
      if (raw === undefined || raw === null || raw === '') continue;
      const extracted = extractReadableValue(raw, depth + 1);
      if (extracted) pairedPieces.push(`${formatRole(key)}: ${extracted}`);
    }
    if (pairedPieces.length > 0) content = pairedPieces.join('\n');
  }

  if (!content) {
    const skipKeys = new Set([
      'id',
      'uuid',
      'conversation_id',
      'parent_id',
      'created_at',
      'updated_at',
      'create_time',
      'update_time',
      'timestamp',
      'role',
      'author',
      'sender',
      'speaker',
      'actor',
      'from',
      'type',
      'status',
      'model',
      'finish_reason',
      'usage',
      'metadata',
      'children',
      'parent'
    ]);
    for (const [key, value] of Object.entries(item)) {
      if (skipKeys.has(key.toLowerCase())) continue;
      if (typeof value === 'string' && value.trim()) {
        content = value.trim();
        break;
      }
      if (value && typeof value === 'object') {
        const extracted = extractReadableValue(value, depth + 1);
        if (extracted) {
          content = extracted;
          break;
        }
      }
    }
  }

  if (!content) return '';
  if (role) return `${role}: ${content}`;
  return content;
}

function tryExtractJsonConversation(candidate) {
  if (!candidate || candidate.value === null || candidate.value === undefined) return '';
  const { key, value } = candidate;
  const lines = [];

  if (Array.isArray(value)) {
    for (const item of value.slice(0, 500)) {
      const line = formatConversationItem(item, 0);
      if (line) lines.push(line);
    }
  } else if (typeof value === 'string') {
    const trimmed = value.trim();
    if (trimmed) lines.push(trimmed);
  } else if (typeof value === 'object') {
    if (key === 'mapping') {
      const nodes = [];
      for (const [nodeId, node] of Object.entries(value).slice(0, 1000)) {
        if (!node || typeof node !== 'object') continue;
        const message = node.message && typeof node.message === 'object' ? node.message : node;
        const createTime =
          typeof message.create_time === 'number'
            ? message.create_time
            : typeof node.create_time === 'number'
              ? node.create_time
              : null;
        nodes.push({ index: nodes.length, createTime, message, nodeId });
      }
      nodes.sort((left, right) => {
        if (left.createTime !== null && right.createTime !== null && left.createTime !== right.createTime) {
          return left.createTime - right.createTime;
        }
        return left.index - right.index;
      });
      for (const node of nodes) {
        const line = formatConversationItem(node.message, 0);
        if (line) lines.push(line);
      }
    } else {
      let handled = false;
      for (const nestedKey of ['messages', 'turns', 'chat_messages', 'items', 'history', 'data']) {
        const nested = findKeyCaseInsensitive(value, nestedKey);
        if (Array.isArray(nested)) {
          for (const item of nested.slice(0, 500)) {
            const line = formatConversationItem(item, 0);
            if (line) lines.push(line);
          }
          handled = true;
          break;
        }
      }
      if (!handled) {
        const line = formatConversationItem(value, 0);
        if (line) lines.push(line);
      }
    }
  }

  const text = lines.join('\n\n').trim();
  if (!text) return '';
  return text.length > MAX_EXTRACTED_CHARS ? text.slice(0, MAX_EXTRACTED_CHARS).trim() : text;
}

function isPromisingConversationCandidate(lowerKey, value) {
  if (value === null || value === undefined) return false;
  if (Array.isArray(value)) {
    if (value.length === 0) return false;
    if (value.some((item) => typeof item === 'string' && item.trim().length > 4)) return true;
    return value.some((item) => item && typeof item === 'object');
  }
  if (typeof value === 'object') {
    const keys = Object.keys(value);
    if (keys.length === 0) return false;
    if (lowerKey === 'mapping') return keys.some((key) => value[key] && typeof value[key] === 'object');
    if (lowerKey === 'conversation') {
      const nested = ['messages', 'turns', 'chat_messages', 'mapping', 'items'];
      return nested.some((key) => {
        const child = findKeyCaseInsensitive(value, key);
        return child && typeof child === 'object' && Object.keys(child).length > 0;
      });
    }
    return keys.some((key) =>
      ['messages', 'turns', 'chat_messages', 'mapping', 'content', 'text', 'items', 'history'].includes(key.toLowerCase())
    );
  }
  if (typeof value === 'string') return lowerKey === 'conversation' && value.trim().length >= MIN_CONTENT_CHARS;
  return false;
}

function extractCandidateTitle(parent, child) {
  const readTitle = (object) => {
    if (!object || typeof object !== 'object' || Array.isArray(object)) return '';
    for (const key of ['title', 'conversation_title', 'name', 'subject']) {
      const value = object[key];
      if (typeof value === 'string' && value.trim()) return value.trim().slice(0, 200);
    }
    return '';
  };
  return readTitle(child) || readTitle(parent);
}

function findConversationCandidates(root) {
  const results = [];
  const queue = [{ value: root, depth: 0 }];
  let visited = 0;

  while (queue.length > 0 && results.length < 6 && visited < 1500) {
    const current = queue.shift();
    visited += 1;
    const { value, depth } = current;
    if (value === null || value === undefined || typeof value !== 'object') continue;
    if (depth > 6) continue;

    if (Array.isArray(value)) {
      const slice = value.length > 50 ? value.slice(0, 50) : value;
      for (const item of slice) {
        if (item && typeof item === 'object') queue.push({ value: item, depth: depth + 1 });
      }
      continue;
    }

    let entries;
    try {
      entries = Object.entries(value);
    } catch {
      continue;
    }
    if (entries.length > 200) entries = entries.slice(0, 200);

    for (const [key, child] of entries) {
      const lowerKey = key.toLowerCase();
      if (CONVERSATION_KEYS.has(lowerKey) && isPromisingConversationCandidate(lowerKey, child)) {
        results.push({
          key: lowerKey,
          value: child,
          title: extractCandidateTitle(value, child)
        });
        if (results.length >= 6) break;
      }
      if (child && typeof child === 'object') {
        queue.push({ value: child, depth: depth + 1 });
      }
    }
  }
  return results;
}

function attachJsonCapture(page, jsonCandidates) {
  const pending = new Set();

  page.on('response', (response) => {
    const task = (async () => {
      try {
        const request = response.request();
        const resourceType = request.resourceType();
        if (resourceType !== 'xhr' && resourceType !== 'fetch') return;
        const status = response.status();
        if (status < 200 || status >= 300) return;

        const headers = await response.headers();
        const contentType = String(headers['content-type'] || '').toLowerCase();
        if (!contentType.includes('application/json') && !contentType.includes('+json')) return;

        const declaredLength = Number.parseInt(String(headers['content-length'] || ''), 10);
        if (Number.isFinite(declaredLength) && declaredLength > MAX_JSON_RESPONSE_BYTES) return;

        let bodyText;
        try {
          bodyText = await response.text();
        } catch {
          return;
        }
        if (!bodyText || bodyText.length > MAX_JSON_RESPONSE_BYTES * 2) return;
        if (Buffer.byteLength(bodyText, 'utf8') > MAX_JSON_RESPONSE_BYTES) return;
        if (!bodyText.includes('"')) return;

        let parsed;
        try {
          parsed = JSON.parse(bodyText);
        } catch {
          return;
        }

        const found = findConversationCandidates(parsed);
        for (const candidate of found) {
          if (jsonCandidates.length >= 6) break;
          jsonCandidates.push(candidate);
        }
      } catch {
        // Ignore responses that disappear during navigation or teardown.
      }
    })();

    pending.add(task);
    task.finally(() => pending.delete(task));
  });

  return pending;
}

function collectPageMeta() {
  const og = document.querySelector('meta[property="og:title"], meta[name="og:title"], meta[name="twitter:title"]');
  const ogContent = og && og.getAttribute('content') ? og.getAttribute('content').trim() : '';
  const title = String(document.title || '').trim() || ogContent;
  return { title: title.slice(0, 300) };
}

function detectLoginOrCaptchaInPage() {
  const body = document.body;
  if (!body) return { hit: false, textLength: 0 };
  const rawText = String(body.innerText || '').trim();
  const compact = rawText.replace(/\s+/g, ' ').trim();
  const textLength = compact.length;
  if (textLength >= 300) return { hit: false, textLength };

  const haystack = `${compact} ${document.title || ''}`;
  const patterns = [
    /扫码登录/,
    /登录后(?:查看|继续|阅读|可见|即可)/,
    /请先登录/,
    /请登录后/,
    /登录即可/,
    /人机验证/,
    /安全验证/,
    /滑块验证/,
    /拖动滑块/,
    /请输入验证码/,
    /验证码登录/,
    /请完成(?:安全|人机)验证/,
    /captcha/i,
    /verify\s+(?:that\s+)?you\s+are\s+(?:a\s+)?human/i,
    /just\s+a\s+moment/i,
    /checking\s+your\s+browser/i,
    /attention\s+required/i,
    /cloudflare/i,
    /turnstile/i,
    /sign\s+in\s+to\s+(?:continue|view|read|access)/i,
    /log\s+in\s+to\s+(?:continue|view|read|access)/i,
    /login\s+to\s+(?:continue|view|read|access)/i,
    /access\s+denied/i
  ];
  for (const pattern of patterns) {
    if (pattern.test(haystack)) return { hit: true, textLength };
  }

  const isVisible = (element) => {
    if (!element) return false;
    const rect = element.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return false;
    const style = window.getComputedStyle(element);
    return style.display !== 'none' && style.visibility !== 'hidden' && style.opacity !== '0';
  };

  const passwordInputs = document.querySelectorAll('input[type="password"]');
  for (const input of passwordInputs) {
    if (isVisible(input)) return { hit: true, textLength };
  }

  const forms = document.querySelectorAll('form');
  for (const form of forms) {
    if (!isVisible(form)) continue;
    const formText = String(form.innerText || form.textContent || '').toLowerCase();
    const hasLoginWord = /(登录|登入|sign\s*in|log\s*in)/i.test(formText);
    if (!hasLoginWord) continue;
    const inputs = form.querySelectorAll('input');
    for (const input of inputs) {
      const type = String(input.getAttribute('type') || '').toLowerCase();
      const hints = `${input.getAttribute('name') || ''} ${input.getAttribute('placeholder') || ''} ${input.getAttribute('autocomplete') || ''}`.toLowerCase();
      if (type === 'password' || /(pass|pwd|phone|mobile|email|account|user|code|otp|sms)/.test(hints)) {
        return { hit: true, textLength };
      }
    }
  }

  const captchaSelectors = [
    'iframe[src*="captcha" i]',
    'iframe[src*="challenge" i]',
    'iframe[src*="turnstile" i]',
    '[class*="captcha" i]',
    '[id*="captcha" i]',
    '[class*="geetest" i]',
    '[id*="geetest" i]',
    '[class*="turnstile" i]',
    '[class*="verify-slider" i]',
    '[class*="slider-verify" i]',
    '[class*="nc_wrapper" i]'
  ];
  for (const selector of captchaSelectors) {
    let nodes;
    try {
      nodes = document.querySelectorAll(selector);
    } catch {
      continue;
    }
    for (const node of nodes) {
      if (isVisible(node)) return { hit: true, textLength };
    }
  }

  return { hit: false, textLength };
}

function waitForRenderableContent() {
  const body = document.body;
  if (!body) return false;
  const text = String(body.innerText || '').replace(/\s+/g, '');
  if (text.length >= 120) return true;
  const main = document.querySelector('main, article, [role="main"], [class*="chat"], [class*="conversation"], [class*="message"], [class*="markdown"]');
  if (main) {
    const mainText = String(main.innerText || main.textContent || '').replace(/\s+/g, '');
    if (mainText.length >= 60) return true;
  }
  const iframes = document.querySelectorAll('iframe');
  for (const frame of iframes) {
    const srcdoc = frame.getAttribute('srcdoc');
    if (srcdoc && /<!doctype\s+html|<html[\s>]/i.test(srcdoc)) return true;
    try {
      const doc = frame.contentDocument;
      if (doc && doc.body) {
        const frameText = String(doc.body.innerText || doc.body.textContent || '').trim();
        if (frameText.length >= 40) return true;
      }
    } catch {
      // Cross-origin iframe; its presence is handled by extraction.
    }
  }
  return false;
}

function extractIframeHtmlArtifact() {
  const maxLength = 512 * 1024;

  const isMeaningfulSrcdoc = (html) => {
    try {
      const doc = new DOMParser().parseFromString(html, 'text/html');
      const body = doc.body;
      if (!body) return false;
      const text = String(body.textContent || '').trim();
      if (text.length >= 20) return true;
      if (body.children.length > 0 && body.querySelector('canvas, svg, script, style, video') !== null) return true;
      return body.children.length >= 2;
    } catch {
      return false;
    }
  };

  const iframes = document.querySelectorAll('iframe');
  for (const frame of iframes) {
    const srcdoc = frame.getAttribute('srcdoc');
    if (srcdoc && srcdoc.trim()) {
      const html = srcdoc.trim();
      if (html.length <= maxLength && /<!doctype\s+html|<html[\s>]/i.test(html) && isMeaningfulSrcdoc(html)) {
        return html;
      }
      continue;
    }

    try {
      const doc = frame.contentDocument;
      if (!doc || !doc.documentElement) continue;
      const body = doc.body;
      if (!body) continue;
      const bodyText = String(body.innerText || body.textContent || '').trim();
      const bodyMarkup = String(body.outerHTML || '').trim();
      if (bodyText.length < 20 && bodyMarkup.length < 80) continue;
      if (body.children.length === 0 && bodyText.length < 20) continue;

      const serialized = `<!DOCTYPE html>\n${doc.documentElement.outerHTML}`;
      if (serialized.length <= maxLength && /<!doctype\s+html|<html[\s>]/i.test(serialized)) {
        return serialized;
      }
    } catch {
      // Cross-origin iframes cannot be read from the parent document.
    }
  }
  return null;
}

function extractRenderedContent() {
  const noiseTags = new Set([
    'SCRIPT',
    'STYLE',
    'NOSCRIPT',
    'TEMPLATE',
    'NAV',
    'FOOTER',
    'ASIDE',
    'SVG',
    'CANVAS',
    'IFRAME',
    'OBJECT',
    'EMBED',
    'VIDEO',
    'AUDIO',
    'BUTTON',
    'SELECT',
    'TEXTAREA'
  ]);
  const blockTags = new Set([
    'P',
    'DIV',
    'SECTION',
    'ARTICLE',
    'MAIN',
    'UL',
    'OL',
    'LI',
    'H1',
    'H2',
    'H3',
    'H4',
    'H5',
    'H6',
    'BLOCKQUOTE',
    'TABLE',
    'THEAD',
    'TBODY',
    'TFOOT',
    'TR',
    'DL',
    'DT',
    'DD',
    'FIGURE',
    'FIGCAPTION',
    'ADDRESS',
    'PRE'
  ]);
  const noisePattern = /(?:^|[\s_-])(?:nav|navbar|navigation|footer|sidebar|menu|cookie|consent|breadcrumb|toolbar|advert|advertisement|ads|banner|social|sharebar|share-bar|login-modal|signin-modal)(?:$|[\s_-])/i;

  if (!document.body) return { title: '', content: '', textLength: 0 };
  if (String(document.documentURI || '').startsWith('chrome-error://')) {
    return { title: '', content: '', textLength: 0 };
  }

  const maxNodes = 6000;
  let visited = 0;
  const parts = [];
  const push = (text) => {
    if (text) parts.push(text);
  };

  const isHidden = (element) => {
    if (element.hidden) return true;
    const ariaHidden = element.getAttribute('aria-hidden');
    if (ariaHidden === 'true') return true;
    const style = window.getComputedStyle(element);
    return style.display === 'none' || style.visibility === 'hidden';
  };

  const isNoiseElement = (element) => {
    if (noiseTags.has(element.tagName)) return true;
    const id = element.id || '';
    const cls = typeof element.className === 'string' ? element.className : '';
    if (id && noisePattern.test(id)) return true;
    if (cls && noisePattern.test(cls)) return true;
    const role = String(element.getAttribute('role') || '').toLowerCase();
    if (role === 'navigation' || role === 'banner' || role === 'contentinfo' || role === 'complementary') return true;
    return false;
  };

  const walk = (node) => {
    if (!node || visited >= maxNodes) return;
    if (node.nodeType === Node.TEXT_NODE) {
      const text = String(node.nodeValue || '').replace(/\s+/g, ' ');
      if (text.trim()) push(text);
      return;
    }
    if (node.nodeType !== Node.ELEMENT_NODE) return;
    visited += 1;
    const element = node;
    if (element.tagName === 'BR') {
      push('\n');
      return;
    }
    if (isNoiseElement(element)) return;
    if (isHidden(element)) return;

    if (element.tagName === 'PRE') {
      const code = String(element.innerText || element.textContent || '')
        .replace(/\r\n/g, '\n')
        .replace(/\r/g, '\n')
        .trim();
      if (code) {
        let lang = '';
        const codeEl = element.querySelector('code');
        const cls = codeEl && typeof codeEl.className === 'string' ? codeEl.className : '';
        const match = cls.match(/(?:language|lang)-([a-z0-9+#-]+)/i);
        if (match) lang = match[1].toLowerCase();
        push(`\n\`\`\`${lang}\n${code.slice(0, 60000)}\n\`\`\`\n`);
      }
      return;
    }

    const isBlock = blockTags.has(element.tagName);
    if (isBlock) push('\n');
    const children = element.childNodes;
    for (let i = 0; i < children.length; i += 1) {
      if (visited >= maxNodes) break;
      walk(children[i]);
    }
    if (isBlock) push('\n');
  };

  let root = document.body;
  const mainCandidate = document.querySelector('main, [role="main"]');
  if (mainCandidate) {
    const mainLen = String(mainCandidate.innerText || mainCandidate.textContent || '').trim().length;
    const bodyLen = String(document.body.innerText || document.body.textContent || '').trim().length;
    if (mainLen >= 120 && mainLen >= bodyLen * 0.5) root = mainCandidate;
  }

  walk(root);

  const rawLines = parts.join('').replace(/\r\n/g, '\n').replace(/\r/g, '\n').split('\n');
  const normalizedLines = [];
  let inFence = false;
  for (const rawLine of rawLines) {
    if (/^\s*\`\`\`/.test(rawLine)) {
      inFence = !inFence;
      normalizedLines.push(rawLine.trim());
      continue;
    }
    if (inFence) {
      normalizedLines.push(rawLine.replace(/\u00a0/g, ' ').replace(/\s+$/, ''));
      continue;
    }
    normalizedLines.push(rawLine.replace(/[ \t\f\v\u00a0]+/g, ' ').trim());
  }

  let content = normalizedLines.join('\n').replace(/\n{3,}/g, '\n\n').trim();
  if (content.length > 120000) content = content.slice(0, 120000).trim();
  return {
    title: String(document.title || '').trim().slice(0, 300),
    content,
    textLength: content.replace(/\s+/g, '').length
  };
}

function buildSummary(content) {
  const normalized = String(content || '').replace(/\s+/g, ' ').trim();
  if (!normalized) return '';
  return normalized.length > 160 ? `${normalized.slice(0, 160)}…` : normalized;
}

async function renderSharePage(targetUrl, initialHostname) {
  const browser = await getBrowser();
  let context = null;

  try {
    let userAgent;
    try {
      userAgent = `Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/${browser.version()} Safari/537.36`;
    } catch {
      userAgent = undefined;
    }

    context = await browser.newContext({
      locale: 'zh-CN',
      viewport: { width: 1280, height: 900 },
      serviceWorkers: 'block',
      acceptDownloads: false,
      javaScriptEnabled: true,
      ...(userAgent ? { userAgent } : {}),
      extraHTTPHeaders: { 'Accept-Language': 'zh-CN,zh;q=0.9,en;q=0.6' }
    });
    context.setDefaultTimeout(EVALUATE_TIMEOUT_MS);
    context.setDefaultNavigationTimeout(NAVIGATION_TIMEOUT_MS);

    const page = await context.newPage();
    page.setDefaultTimeout(EVALUATE_TIMEOUT_MS);
    page.setDefaultNavigationTimeout(NAVIGATION_TIMEOUT_MS);
    page.on('dialog', (dialog) => {
      dialog.dismiss().catch(() => {});
    });
    page.on('popup', (popup) => {
      popup.close().catch(() => {});
    });

    const hostAllowCache = new Map();
    hostAllowCache.set(initialHostname, true);

    const isAllowedRemoteHost = async (hostname) => {
      if (!hostname || isBlockedHostname(hostname)) return false;
      if (isIpLiteral(hostname)) return isPublicIpAddress(hostname);
      if (hostAllowCache.has(hostname)) return hostAllowCache.get(hostname);
      try {
        const records = await dns.promises.lookup(hostname, { all: true, verbatim: true });
        const allowed =
          Array.isArray(records) &&
          records.length > 0 &&
          records.every((record) => isPublicIpAddress(record && record.address));
        hostAllowCache.set(hostname, allowed);
        return allowed;
      } catch {
        hostAllowCache.set(hostname, false);
        return false;
      }
    };

    await page.route('**/*', async (route) => {
      try {
        const request = route.request();
        const rawUrl = request.url();
        let parsed;
        try {
          parsed = new URL(rawUrl);
        } catch {
          await route.abort('blockedbyclient').catch(() => {});
          return;
        }
        const protocol = parsed.protocol.toLowerCase();
        if (protocol === 'data:' || protocol === 'blob:') {
          await route.continue().catch(() => {});
          return;
        }
        if (protocol !== 'http:' && protocol !== 'https:') {
          await route.abort('blockedbyclient').catch(() => {});
          return;
        }
        const hostname = normalizeHostname(parsed.hostname);
        if (!hostname || isBlockedHostname(hostname)) {
          await route.abort('blockedbyclient').catch(() => {});
          return;
        }
        const resourceType = request.resourceType();
        if (resourceType === 'media' || resourceType === 'font') {
          await route.abort('blockedbyclient').catch(() => {});
          return;
        }
        const allowed = await isAllowedRemoteHost(hostname);
        if (!allowed) {
          await route.abort('blockedbyclient').catch(() => {});
          return;
        }
        await route.continue().catch(() => {});
      } catch {
        try {
          await route.abort('blockedbyclient');
        } catch {
          // Route may already be handled or disposed.
        }
      }
    });

    const jsonCandidates = [];
    const pendingJsonReads = attachJsonCapture(page, jsonCandidates);

    let navigationError = null;
    try {
      await page.goto(targetUrl, { waitUntil: 'domcontentloaded', timeout: NAVIGATION_TIMEOUT_MS });
    } catch (error) {
      navigationError = error;
    }

    if (navigationError) {
      const docState = await page
        .evaluate(() => ({ uri: String(document.documentURI || '') }))
        .catch(() => null);
      if (!docState || !docState.uri || docState.uri === 'about:blank' || docState.uri.startsWith('chrome-error://')) {
        return { status: 'manual_assist', title_hint: '', reason: MANUAL_INSUFFICIENT_REASON };
      }
    }

    await page.waitForLoadState('networkidle', { timeout: NETWORK_IDLE_TIMEOUT_MS }).catch(() => {});

    let meta = await page.evaluate(collectPageMeta).catch(() => ({ title: '' }));
    let loginCheck = await page.evaluate(detectLoginOrCaptchaInPage).catch(() => null);
    if (loginCheck && loginCheck.hit) {
      return {
        status: 'manual_assist',
        title_hint: (meta && meta.title) || '',
        reason: MANUAL_LOGIN_REASON
      };
    }

    await page.waitForFunction(waitForRenderableContent, null, { timeout: CONTENT_WAIT_TIMEOUT_MS }).catch(() => {});

    if (pendingJsonReads.size > 0) {
      await Promise.race([
        Promise.allSettled(Array.from(pendingJsonReads)),
        new Promise((resolve) => setTimeout(resolve, PENDING_JSON_WAIT_MS))
      ]).catch(() => {});
    }

    meta = await page.evaluate(collectPageMeta).catch(() => meta || { title: '' });
    loginCheck = await page.evaluate(detectLoginOrCaptchaInPage).catch(() => null);
    if (loginCheck && loginCheck.hit) {
      return {
        status: 'manual_assist',
        title_hint: (meta && meta.title) || '',
        reason: MANUAL_LOGIN_REASON
      };
    }

    let jsonContent = '';
    let jsonShortFallback = '';
    let jsonTitle = '';
    for (const candidate of jsonCandidates) {
      const text = tryExtractJsonConversation(candidate);
      if (!text) continue;
      const candidateTitle = candidate.title || '';
      if (text.replace(/\s+/g, '').length >= MIN_CONTENT_CHARS) {
        if (text.length > jsonContent.length) {
          jsonContent = text;
          jsonTitle = candidateTitle || jsonTitle;
        }
      } else if (!jsonContent && text.length > jsonShortFallback.length) {
        jsonShortFallback = text;
        jsonTitle = candidateTitle || jsonTitle;
      }
    }
    if (!jsonContent && jsonShortFallback) jsonContent = jsonShortFallback;

    const rawIframeHtml = await page.evaluate(extractIframeHtmlArtifact).catch(() => null);
    let htmlArtifact = null;
    if (
      typeof rawIframeHtml === 'string' &&
      /<!doctype\s+html|<html[\s>]/i.test(rawIframeHtml) &&
      Buffer.byteLength(rawIframeHtml, 'utf8') <= MAX_IFRAME_HTML_BYTES
    ) {
      htmlArtifact = rawIframeHtml;
    }

    const domResult = await page.evaluate(extractRenderedContent).catch(() => null);
    const domContent = domResult && typeof domResult.content === 'string' ? domResult.content.trim() : '';
    const pageTitle = String((meta && meta.title) || (domResult && domResult.title) || '').trim();

    const jsonCompactLength = jsonContent.replace(/\s+/g, '').length;
    const domCompactLength = domContent.replace(/\s+/g, '').length;
    let content = '';
    if (jsonCompactLength >= MIN_CONTENT_CHARS) {
      content = jsonContent;
    } else if (domCompactLength >= MIN_CONTENT_CHARS) {
      content = domContent;
    } else if (jsonContent.length >= domContent.length) {
      content = jsonContent;
    } else {
      content = domContent;
    }
    content = content.slice(0, MAX_EXTRACTED_CHARS).trim();

    const effectiveLength = content.replace(/\s+/g, '').length;
    const title = String(jsonTitle || pageTitle || '').trim().slice(0, 200);
    if (effectiveLength >= MIN_CONTENT_CHARS || htmlArtifact) {
      return {
        status: 'extracted',
        title,
        content,
        html_artifact: htmlArtifact,
        summary: buildSummary(content)
      };
    }

    return {
      status: 'manual_assist',
      title_hint: String(pageTitle || jsonTitle || '').trim().slice(0, 200),
      reason: MANUAL_INSUFFICIENT_REASON
    };
  } finally {
    if (context) {
      await context.close().catch(() => {});
    }
  }
}

function readJsonBody(req, limitBytes) {
  return new Promise((resolve, reject) => {
    const chunks = [];
    let total = 0;
    let settled = false;

    const rejectWith = (statusCode, code) => {
      if (settled) return;
      settled = true;
      const error = new Error(code);
      error.statusCode = statusCode;
      reject(error);
    };

    req.on('data', (chunk) => {
      if (settled) return;
      total += chunk.length;
      if (total > limitBytes) {
        chunks.length = 0;
        rejectWith(413, 'payload_too_large');
        req.resume();
        return;
      }
      chunks.push(chunk);
    });

    req.on('end', () => {
      if (settled) return;
      settled = true;
      const raw = Buffer.concat(chunks).toString('utf8').trim();
      if (!raw) {
        const error = new Error('invalid_json');
        error.statusCode = 400;
        reject(error);
        return;
      }
      try {
        resolve(JSON.parse(raw));
      } catch {
        const error = new Error('invalid_json');
        error.statusCode = 400;
        reject(error);
      }
    });

    req.on('aborted', () => {
      rejectWith(400, 'request_aborted');
    });

    req.on('error', (error) => {
      if (settled) return;
      settled = true;
      reject(error);
    });
  });
}

function sendJson(res, statusCode, payload) {
  if (res.writableEnded || res.destroyed) return;
  const body = Buffer.from(JSON.stringify(payload), 'utf8');
  try {
    res.writeHead(statusCode, {
      'Content-Type': 'application/json; charset=utf-8',
      'Content-Length': String(body.length),
      'Cache-Control': 'no-store',
      'X-Content-Type-Options': 'nosniff'
    });
    res.end(body);
  } catch {
    // Client disconnected before the response could be written.
  }
}

const server = http.createServer(async (req, res) => {
  try {
    const method = String(req.method || 'GET').toUpperCase();
    let pathname = '/';
    try {
      const requestUrl = new URL(req.url || '/', `http://${req.headers.host || '127.0.0.1'}`);
      pathname = requestUrl.pathname;
    } catch {
      return sendJson(res, 400, { error: 'invalid_request', message: 'Malformed request url' });
    }

    if (pathname === '/health') {
      if (method !== 'GET' && method !== 'HEAD') {
        return sendJson(res, 405, { error: 'method_not_allowed', message: 'Method not allowed' });
      }
      return sendJson(res, 200, { status: 'ok' });
    }

    if (pathname === '/render') {
      if (method !== 'POST') {
        return sendJson(res, 405, { error: 'method_not_allowed', message: 'Method not allowed' });
      }

      let body;
      try {
        body = await readJsonBody(req, MAX_BODY_BYTES);
      } catch (error) {
        if (error && error.statusCode === 413) {
          return sendJson(res, 413, { error: 'payload_too_large', message: 'Request body exceeds 16KB limit' });
        }
        if (error && error.statusCode === 400) {
          return sendJson(res, 400, { error: 'invalid_json', message: 'Request body must be valid JSON' });
        }
        return sendJson(res, 400, { error: 'invalid_request', message: 'Failed to read request body' });
      }

      if (!body || typeof body !== 'object' || Array.isArray(body)) {
        return sendJson(res, 400, { error: 'invalid_body', message: 'Request body must be a JSON object' });
      }

      const validation = await validateTargetUrl(body.url);
      if (!validation.ok) {
        return sendJson(res, validation.statusCode || 400, {
          error: validation.error,
          message: validation.message
        });
      }

      const slotAcquired = await acquireRenderSlot();
      if (!slotAcquired) {
        return sendJson(res, 503, { error: 'renderer_busy', message: 'Renderer concurrency limit reached' });
      }

      let result;
      try {
        result = await renderSharePage(validation.url, validation.hostname);
      } catch {
        return sendJson(res, 500, { error: 'render_failed', message: 'Failed to render target page' });
      } finally {
        releaseRenderSlot();
      }
      return sendJson(res, 200, result);
    }

    return sendJson(res, 404, { error: 'not_found', message: 'Not found' });
  } catch {
    return sendJson(res, 500, { error: 'internal_error', message: 'Internal server error' });
  }
});

server.listen(PORT, HOST, () => {
  console.log(`[link-renderer] listening on http://${HOST}:${PORT}`);
});

server.on('error', (error) => {
  console.error(`[link-renderer] server error: ${error && error.message ? error.message : 'unknown'}`);
  process.exitCode = 1;
});

let shuttingDown = false;
async function shutdown() {
  if (shuttingDown) return;
  shuttingDown = true;
  try {
    server.close();
  } catch {
    // Server might already be closed.
  }
  try {
    if (browserInstance && browserInstance.isConnected()) {
      await browserInstance.close();
    }
  } catch {
    // Browser process might already have exited.
  }
  process.exit(0);
}

process.on('SIGTERM', shutdown);
process.on('SIGINT', shutdown);

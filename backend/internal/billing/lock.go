package billing

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	runLockKeyPrefix   = "fc:runlock:"
	lockDialTimeout    = 2 * time.Second
	lockReleaseTimeout = 2 * time.Second

	unlockScript = "if redis.call('get',KEYS[1])==ARGV[1] then return redis.call('del',KEYS[1]) else return 0 end"
)

// ErrInvalidLockTTL is returned when a non-positive lock TTL is requested.
var ErrInvalidLockTTL = errors.New("invalid run lock ttl")

// RunLocker enforces single-flight run concurrency per user.
type RunLocker interface {
	Acquire(ctx context.Context, userID string, ttl time.Duration) (release func(), ok bool, err error)
}

// NewRunLocker builds a Redis-backed locker when redisAddr is configured
// (host:port or redis://[:pass@]host:port, matching cmd/api's checkRedis),
// and a pure in-memory locker otherwise. Redis dial failures degrade to the
// in-memory locker so temporary blips never break requests.
func NewRunLocker(redisAddr string) RunLocker {
	mem := NewMemoryLocker()
	addr := strings.TrimSpace(redisAddr)
	if addr == "" {
		return mem
	}
	host, password, err := parseRedisAddr(addr)
	if err != nil {
		return mem
	}
	return &redisLocker{host: host, password: password, fallback: mem}
}

func parseRedisAddr(rawAddr string) (host, password string, err error) {
	host = rawAddr
	if strings.Contains(rawAddr, "://") {
		u, parseErr := url.Parse(rawAddr)
		if parseErr != nil || u.Host == "" {
			return "", "", errors.New("invalid redis address")
		}
		host = u.Host
		if u.User != nil {
			password, _ = u.User.Password()
		}
	}
	if _, _, splitErr := net.SplitHostPort(host); splitErr != nil {
		host = net.JoinHostPort(host, "6379")
	}
	return host, password, nil
}

func newLockToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func validateLockArgs(ctx context.Context, userID string, ttl time.Duration) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return "", ErrUserNotFound
	}
	if ttl <= 0 {
		return "", ErrInvalidLockTTL
	}
	return userID, nil
}

// MemoryLocker is a thread-safe per-user mutex map with TTL expiry.
type MemoryLocker struct {
	mu    sync.Mutex
	locks map[string]memoryLock
}

type memoryLock struct {
	token     string
	expiresAt time.Time
}

func NewMemoryLocker() *MemoryLocker {
	return &MemoryLocker{locks: make(map[string]memoryLock)}
}

func (m *MemoryLocker) Acquire(ctx context.Context, userID string, ttl time.Duration) (func(), bool, error) {
	userID, err := validateLockArgs(ctx, userID, ttl)
	if err != nil {
		return nil, false, err
	}
	token, err := newLockToken()
	if err != nil {
		return nil, false, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if cur, held := m.locks[userID]; held && cur.expiresAt.After(now) {
		return nil, false, nil
	}
	m.locks[userID] = memoryLock{token: token, expiresAt: now.Add(ttl)}
	release := func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if cur, held := m.locks[userID]; held && cur.token == token {
			delete(m.locks, userID)
		}
	}
	return release, true, nil
}

type redisLocker struct {
	host     string
	password string
	fallback *MemoryLocker
}

func (r *redisLocker) Acquire(ctx context.Context, userID string, ttl time.Duration) (func(), bool, error) {
	userID, err := validateLockArgs(ctx, userID, ttl)
	if err != nil {
		return nil, false, err
	}
	token, err := newLockToken()
	if err != nil {
		return nil, false, err
	}

	conn, reader, err := r.connect(ctx)
	if err != nil {
		return r.fallback.Acquire(ctx, userID, ttl)
	}
	defer conn.Close()

	key := runLockKeyPrefix + userID
	ttlMs := ttl.Milliseconds()
	if ttlMs < 1 {
		ttlMs = 1
	}
	if err := writeRESPCommand(conn, "SET", key, token, "NX", "PX", strconv.FormatInt(ttlMs, 10)); err != nil {
		return r.fallback.Acquire(ctx, userID, ttl)
	}
	reply, err := readRESPReply(reader)
	if err != nil {
		return r.fallback.Acquire(ctx, userID, ttl)
	}
	if reply.kind == '-' {
		return nil, false, fmt.Errorf("redis run lock rejected: %s", reply.str)
	}
	if reply.isNil {
		return nil, false, nil
	}
	if reply.kind != '+' || reply.str != "OK" {
		return nil, false, errors.New("unexpected redis run lock reply")
	}

	var once sync.Once
	release := func() {
		once.Do(func() { r.releaseRedis(key, token) })
	}
	return release, true, nil
}

// releaseRedis runs the atomic compare-and-delete on a fresh background
// context so client disconnects can never strand the unlock. TTL is the
// backstop if Redis is unreachable at release time.
func (r *redisLocker) releaseRedis(key, token string) {
	ctx, cancel := context.WithTimeout(context.Background(), lockReleaseTimeout)
	defer cancel()
	conn, reader, err := r.connect(ctx)
	if err != nil {
		return
	}
	defer conn.Close()
	if err := writeRESPCommand(conn, "EVAL", unlockScript, "1", key, token); err != nil {
		return
	}
	_, _ = readRESPReply(reader)
}

func (r *redisLocker) connect(ctx context.Context) (net.Conn, *bufio.Reader, error) {
	dialCtx, cancel := context.WithTimeout(ctx, lockDialTimeout)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(dialCtx, "tcp", r.host)
	if err != nil {
		return nil, nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(lockDialTimeout))
	reader := bufio.NewReader(conn)
	if r.password != "" {
		if err := writeRESPCommand(conn, "AUTH", r.password); err != nil {
			conn.Close()
			return nil, nil, err
		}
		reply, err := readRESPReply(reader)
		if err != nil {
			conn.Close()
			return nil, nil, err
		}
		if reply.kind != '+' || reply.str != "OK" {
			conn.Close()
			return nil, nil, errors.New("redis auth failed")
		}
	}
	return conn, reader, nil
}

func writeRESPCommand(w io.Writer, args ...string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, arg := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(arg), arg)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

type respReply struct {
	kind  byte
	str   string
	num   int64
	isNil bool
}

func readRESPReply(r *bufio.Reader) (respReply, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return respReply{}, err
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return respReply{}, errors.New("empty redis reply")
	}
	switch line[0] {
	case '+', '-':
		return respReply{kind: line[0], str: line[1:]}, nil
	case ':':
		n, err := strconv.ParseInt(line[1:], 10, 64)
		if err != nil {
			return respReply{}, err
		}
		return respReply{kind: ':', num: n}, nil
	case '$':
		n, err := strconv.Atoi(line[1:])
		if err != nil {
			return respReply{}, err
		}
		if n < 0 {
			return respReply{kind: '$', isNil: true}, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return respReply{}, err
		}
		return respReply{kind: '$', str: string(buf[:n])}, nil
	case '*':
		n, err := strconv.Atoi(line[1:])
		if err != nil {
			return respReply{}, err
		}
		if n < 0 {
			return respReply{kind: '*', isNil: true}, nil
		}
		for i := 0; i < n; i++ {
			if _, err := readRESPReply(r); err != nil {
				return respReply{}, err
			}
		}
		return respReply{kind: '*'}, nil
	default:
		return respReply{}, fmt.Errorf("unexpected redis reply type %q", line[0])
	}
}
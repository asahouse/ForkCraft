// Package redactor implements the backend PII & secret redaction rules
// defined in SPEC Section 4.1 (mirrors the frontend useRedactor rules).
package redactor

import "regexp"

type Severity string

const (
	SeverityHigh   Severity = "high"
	SeverityMedium Severity = "medium"
)

type Category string

const (
	CategoryAPIKey      Category = "api_key"
	CategoryBearerToken Category = "bearer_token"
	CategoryCloudKey    Category = "cloud_key"
	CategoryPhone       Category = "phone"
	CategoryIDCard      Category = "id_card"
	CategoryEmail       Category = "email"
	CategoryPrivateIP   Category = "private_ip"
)

// Exact placeholders mandated by SPEC Section 4.1.
const (
	PlaceholderAPIKey    = "[已脱敏_API_KEY]"
	PlaceholderToken     = "Bearer [已脱敏_TOKEN]"
	PlaceholderCloudKey  = "[已脱敏_CLOUD_KEY]"
	PlaceholderPhone     = "[已脱敏_手机号]"
	PlaceholderIDCard    = "[已脱敏_身份证]"
	PlaceholderEmail     = "[已脱敏_邮箱]"
	PlaceholderPrivateIP = "[已脱敏_内网IP]"
)

var (
	reAPIKey = regexp.MustCompile(`\bsk-[a-zA-Z0-9_-]{20,}\b`)
	reBearer = regexp.MustCompile(`Bearer\s+[A-Za-z0-9\-._~+/]+=*`)
	reCloud  = regexp.MustCompile(`\b(?:LTAI[A-Za-z0-9]{12,24}|AKIA[0-9A-Z]{16}|AKID[A-Za-z0-9]{32})\b`)

	// Phone / ID card use body regexes plus manual digit-boundary checks because
	// Go RE2 does not support lookbehind/lookahead assertions.
	rePhone  = regexp.MustCompile(`1[3-9]\d{9}`)
	reIDCard = regexp.MustCompile(`[1-9]\d{5}(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dXx]`)

	reEmail     = regexp.MustCompile(`[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}`)
	rePrivateIP = regexp.MustCompile(`\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b`)
)

type rule struct {
	category      Category
	severity      Severity
	placeholder   string
	re            *regexp.Regexp
	digitBoundary bool
	secret        bool
}

// rules are ordered by matching priority (high risk first).
var rules = []rule{
	{category: CategoryAPIKey, severity: SeverityHigh, placeholder: PlaceholderAPIKey, re: reAPIKey, secret: true},
	{category: CategoryBearerToken, severity: SeverityHigh, placeholder: PlaceholderToken, re: reBearer, secret: true},
	{category: CategoryCloudKey, severity: SeverityHigh, placeholder: PlaceholderCloudKey, re: reCloud, secret: true},
	{category: CategoryIDCard, severity: SeverityHigh, placeholder: PlaceholderIDCard, re: reIDCard, digitBoundary: true},
	{category: CategoryPhone, severity: SeverityMedium, placeholder: PlaceholderPhone, re: rePhone, digitBoundary: true},
	{category: CategoryEmail, severity: SeverityMedium, placeholder: PlaceholderEmail, re: reEmail},
	{category: CategoryPrivateIP, severity: SeverityMedium, placeholder: PlaceholderPrivateIP, re: rePrivateIP},
}

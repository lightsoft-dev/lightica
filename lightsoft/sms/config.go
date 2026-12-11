package main

import (
	"bufio"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// PathPrefix is the URL prefix the relay answers under. Only PathPrefix+"/webhook"
// is published to the internet (through its own Cloudflare tunnel); health
// stays on the loopback listener.
const PathPrefix = "/sms"

// Config holds everything the relay reads at start. Values come from the
// process environment first, then from the env file (EnvFile), then defaults.
type Config struct {
	Addr    string
	DataDir string
	DBPath  string
	EnvFile string

	// Multica (production API on this Mac).
	APIURL      string
	Token       string // personal access token of the relay account
	WorkspaceID string
	ProjectID   string // project the per-sender conversation issues go into
	AgentID     string // the restricted agent that answers

	// Provider (inbound webhook + outbound messages).
	Provider          string // "koreaaitel" or "log" (dry run: nothing is sent)
	ProviderAPIURL    string
	ProviderAccountID string
	ProviderAPIKey    string
	WebhookURL        string   // exact URL registered with the provider; part of the signature
	WebhookSecrets    []string // current signing secret, optionally the previous one during rotation
	FromNumber        string   // our number; replies are sent from it
	AllowedIPs        []netip.Prefix

	// Limits and behaviour.
	DailyPerSender int // inbound messages forwarded per sender per day (KST)
	DailyTotal     int // inbound messages forwarded per day (KST), all senders
	DailySendCap   int // outbound messages per day (KST), safety net
	MaxInboundRune int // longer inbound text is cut
	MaxReplyRunes  int // longer replies are cut (the agent is told to stay short)
	ReplyTimeout   time.Duration
	PollInterval   time.Duration
	MaxMessageAge  time.Duration // older signed webhooks are ignored (replay window)
	IntroText      string        // prepended to the first reply to a sender
	TimeoutText    string        // sent when no reply arrived in time; empty disables
	StopConfirm    string        // sent once after an opt-out; empty disables
	IssueTitle     string        // fmt pattern with one %s for the masked number
	PepperFile     string
}

const (
	defaultIntro   = "[AI 자동응답] 이 번호는 AI가 답합니다. 대화 내용은 저장됩니다. 그만 받으려면 '중지'를 보내 주세요."
	defaultTimeout = "지금은 답을 드리기 어렵습니다. 잠시 후 다시 보내 주세요."
)

func loadConfig() (Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, fmt.Errorf("resolve home: %w", err)
	}
	dataDir := os.Getenv("LIGHTSOFT_SMS_DATA_DIR")
	if strings.TrimSpace(dataDir) == "" {
		dataDir = filepath.Join(home, ".multica", "sms")
	}
	envFile := os.Getenv("LIGHTSOFT_SMS_ENV_FILE")
	if strings.TrimSpace(envFile) == "" {
		envFile = filepath.Join(dataDir, "sms.env")
	}
	fileVals, err := readEnvFile(envFile)
	if err != nil {
		return Config{}, err
	}
	get := func(key, fallback string) string {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
		if v := strings.TrimSpace(fileVals[key]); v != "" {
			return v
		}
		return fallback
	}
	// Texts may legitimately be set to empty to disable them, so they are read
	// with "present" semantics instead of falling back on empty.
	text := func(key, fallback string) string {
		if v, ok := os.LookupEnv(key); ok {
			return unescapeNewlines(v)
		}
		if v, ok := fileVals[key]; ok {
			return unescapeNewlines(v)
		}
		return fallback
	}

	cfg := Config{
		Addr:              get("LIGHTSOFT_SMS_ADDR", "127.0.0.1:13600"),
		DataDir:           dataDir,
		DBPath:            get("LIGHTSOFT_SMS_DB", filepath.Join(dataDir, "sms.db")),
		EnvFile:           envFile,
		APIURL:            strings.TrimRight(get("LIGHTSOFT_SMS_API_URL", "http://127.0.0.1:8080"), "/"),
		Token:             get("LIGHTSOFT_SMS_MULTICA_TOKEN", ""),
		WorkspaceID:       get("LIGHTSOFT_SMS_WORKSPACE_ID", ""),
		ProjectID:         get("LIGHTSOFT_SMS_PROJECT_ID", ""),
		AgentID:           get("LIGHTSOFT_SMS_AGENT_ID", ""),
		Provider:          get("LIGHTSOFT_SMS_PROVIDER", "koreaaitel"),
		ProviderAPIURL:    strings.TrimRight(get("LIGHTSOFT_SMS_PROVIDER_API_URL", "https://api.koreaaitel.com"), "/"),
		ProviderAccountID: get("LIGHTSOFT_SMS_PROVIDER_ACCOUNT_ID", ""),
		ProviderAPIKey:    get("LIGHTSOFT_SMS_PROVIDER_API_KEY", ""),
		WebhookURL:        get("LIGHTSOFT_SMS_WEBHOOK_URL", ""),
		FromNumber:        normalizeLoose(get("LIGHTSOFT_SMS_FROM", "")),
		IntroText:         text("LIGHTSOFT_SMS_INTRO_TEXT", defaultIntro),
		TimeoutText:       text("LIGHTSOFT_SMS_TIMEOUT_TEXT", defaultTimeout),
		StopConfirm:       text("LIGHTSOFT_SMS_STOP_CONFIRM_TEXT", ""),
		IssueTitle:        get("LIGHTSOFT_SMS_ISSUE_TITLE", "문자 대화 %s"),
		PepperFile:        get("LIGHTSOFT_SMS_PEPPER_FILE", filepath.Join(dataDir, "pepper.key")),
	}
	for _, s := range []string{get("LIGHTSOFT_SMS_WEBHOOK_SECRET", ""), get("LIGHTSOFT_SMS_WEBHOOK_SECRET_PREVIOUS", "")} {
		if s != "" {
			cfg.WebhookSecrets = append(cfg.WebhookSecrets, s)
		}
	}
	for _, part := range strings.Split(get("LIGHTSOFT_SMS_ALLOWED_IPS", ""), ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		p, err := netip.ParsePrefix(part)
		if err != nil {
			addr, aerr := netip.ParseAddr(part)
			if aerr != nil {
				return Config{}, fmt.Errorf("LIGHTSOFT_SMS_ALLOWED_IPS: %q is not an IP or CIDR", part)
			}
			p = netip.PrefixFrom(addr, addr.BitLen())
		}
		cfg.AllowedIPs = append(cfg.AllowedIPs, p.Masked())
	}

	ints := []struct {
		key  string
		def  int
		min  int
		dest *int
	}{
		{"LIGHTSOFT_SMS_DAILY_PER_SENDER", 20, 1, &cfg.DailyPerSender},
		{"LIGHTSOFT_SMS_DAILY_TOTAL", 200, 1, &cfg.DailyTotal},
		{"LIGHTSOFT_SMS_DAILY_SEND_CAP", 300, 1, &cfg.DailySendCap},
		{"LIGHTSOFT_SMS_MAX_INBOUND_CHARS", 1000, 10, &cfg.MaxInboundRune},
		{"LIGHTSOFT_SMS_MAX_REPLY_CHARS", 500, 20, &cfg.MaxReplyRunes},
	}
	for _, it := range ints {
		n, err := strconv.Atoi(get(it.key, strconv.Itoa(it.def)))
		if err != nil || n < it.min {
			return Config{}, fmt.Errorf("%s must be a number of at least %d", it.key, it.min)
		}
		*it.dest = n
	}
	durs := []struct {
		key  string
		def  string
		min  time.Duration
		dest *time.Duration
	}{
		{"LIGHTSOFT_SMS_REPLY_TIMEOUT", "20m", time.Minute, &cfg.ReplyTimeout},
		{"LIGHTSOFT_SMS_POLL_INTERVAL", "3s", 500 * time.Millisecond, &cfg.PollInterval},
		{"LIGHTSOFT_SMS_MAX_MESSAGE_AGE", "48h", time.Hour, &cfg.MaxMessageAge},
	}
	for _, it := range durs {
		d, err := time.ParseDuration(get(it.key, it.def))
		if err != nil || d < it.min {
			return Config{}, fmt.Errorf("%s must be a duration of at least %s", it.key, it.min)
		}
		*it.dest = d
	}
	if strings.Count(cfg.IssueTitle, "%s") != 1 {
		return Config{}, fmt.Errorf("LIGHTSOFT_SMS_ISSUE_TITLE must contain exactly one %%s")
	}
	return cfg, nil
}

// validateServe checks what the long-running relay needs. CLI subcommands
// that only touch the local database do not need the Multica or provider
// settings.
func (c Config) validateServe() error {
	var missing []string
	need := map[string]string{
		"LIGHTSOFT_SMS_MULTICA_TOKEN": c.Token,
		"LIGHTSOFT_SMS_WORKSPACE_ID":  c.WorkspaceID,
		"LIGHTSOFT_SMS_PROJECT_ID":    c.ProjectID,
		"LIGHTSOFT_SMS_AGENT_ID":      c.AgentID,
		"LIGHTSOFT_SMS_WEBHOOK_URL":   c.WebhookURL,
		"LIGHTSOFT_SMS_FROM":          c.FromNumber,
	}
	if len(c.WebhookSecrets) == 0 {
		missing = append(missing, "LIGHTSOFT_SMS_WEBHOOK_SECRET")
	}
	switch c.Provider {
	case "koreaaitel":
		need["LIGHTSOFT_SMS_PROVIDER_ACCOUNT_ID"] = c.ProviderAccountID
		need["LIGHTSOFT_SMS_PROVIDER_API_KEY"] = c.ProviderAPIKey
	case "log":
	default:
		return fmt.Errorf("LIGHTSOFT_SMS_PROVIDER must be koreaaitel or log, got %q", c.Provider)
	}
	for k, v := range need {
		if v == "" {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("missing settings (env or %s): %s", c.EnvFile, strings.Join(missing, ", "))
	}
	if !strings.HasPrefix(c.WebhookURL, "https://") && !strings.HasPrefix(c.WebhookURL, "http://127.0.0.1") {
		return fmt.Errorf("LIGHTSOFT_SMS_WEBHOOK_URL must be the https URL registered with the provider")
	}
	return nil
}

// readEnvFile reads KEY=VALUE lines. The file holds the Multica token and the
// provider keys, so it must not be readable by anyone else. A missing file is
// not an error (everything may come from the environment).
func readEnvFile(path string) (map[string]string, error) {
	out := map[string]string{}
	fi, err := os.Stat(path)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s must not be readable by group or others (chmod 600)", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
		out[strings.TrimSpace(k)] = v
	}
	return out, sc.Err()
}

func unescapeNewlines(s string) string { return strings.ReplaceAll(s, `\n`, "\n") }

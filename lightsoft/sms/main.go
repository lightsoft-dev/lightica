// Command lightsoft-sms relays a text-message number to Multica: every sender
// gets their own conversation issue, a restricted agent answers there, and the
// answer goes back to the sender as a text message (LIGH-925).
//
//	lightsoft-sms [serve]                 run the relay (launchd runs this)
//	lightsoft-sms check                   validate settings without starting
//	lightsoft-sms status                  today's counts and conversations (masked)
//	lightsoft-sms block <number>          ignore a number from now on
//	lightsoft-sms unblock <number>
//	lightsoft-sms mock-webhook --from <number> --body <text>
//	                                      send a signed test webhook to the local relay
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"
)

func main() {
	syscall.Umask(0o077)
	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "check":
		err = check()
	case "status":
		err = status()
	case "block", "unblock":
		err = setBlocked(args, cmd == "block")
	case "mock-webhook":
		err = mockWebhook(args)
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		err = fmt.Errorf("unknown command %q\n%s", cmd, usage)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "lightsoft-sms:", err)
		os.Exit(1)
	}
}

const usage = `usage:
  lightsoft-sms [serve]                 run the relay
  lightsoft-sms check                   validate settings without starting
  lightsoft-sms status                  today's counts and conversations (numbers masked)
  lightsoft-sms block <number>          ignore this number from now on
  lightsoft-sms unblock <number>
  lightsoft-sms mock-webhook --from <number> --body <text> [--to <number>]
                                        send a signed test webhook to the local relay
`

func openLocal(cfg Config) (*Store, Pepper, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, nil, err
	}
	pepper, err := loadOrCreatePepper(cfg.PepperFile)
	if err != nil {
		return nil, nil, err
	}
	st, err := openStore(cfg.DBPath)
	if err != nil {
		return nil, nil, err
	}
	return st, pepper, nil
}

func serve() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if err := cfg.validateServe(); err != nil {
		return err
	}
	st, pepper, err := openLocal(cfg)
	if err != nil {
		return err
	}
	defer st.Close()

	var sender MessageSender = logSender{}
	if cfg.Provider == "koreaaitel" {
		sender = newKoreaAITel(cfg.ProviderAPIURL, cfg.ProviderAccountID, cfg.ProviderAPIKey, cfg.FromNumber)
	}
	relay := newRelay(cfg, st, newMulticaClient(cfg.APIURL, cfg.Token, cfg.WorkspaceID), sender, pepper)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go relay.runQueue(ctx)
	go relay.runReplies(ctx)
	go relay.runPrune(ctx)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           relay.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      20 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	log.Printf("lightsoft-sms listening on %s%s (provider %s, api %s, limits %d/sender %d/day, send cap %d/day)",
		cfg.Addr, PathPrefix, cfg.Provider, cfg.APIURL, cfg.DailyPerSender, cfg.DailyTotal, cfg.DailySendCap)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// check validates the settings the relay needs and prints a summary without
// any secret value.
func check() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if err := cfg.validateServe(); err != nil {
		return err
	}
	if _, err := loadOrCreatePepper(cfg.PepperFile); err != nil {
		return err
	}
	fmt.Printf("ok: provider %s, from %s, webhook %s, limits %d/sender %d/day, send cap %d/day, reply timeout %s\n",
		cfg.Provider, maskPhone(cfg.FromNumber), cfg.WebhookURL, cfg.DailyPerSender, cfg.DailyTotal, cfg.DailySendCap, cfg.ReplyTimeout)
	return nil
}

func status() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	st, _, err := openLocal(cfg)
	if err != nil {
		return err
	}
	defer st.Close()
	ctx := context.Background()
	now := time.Now()
	since := dayStart(now)
	byState, bySender, err := st.InboundCounts(ctx, since)
	if err != nil {
		return err
	}
	sent, err := st.SentSince(ctx, since)
	if err != nil {
		return err
	}
	forwarded := byState[stateQueued] + byState[statePosted] + byState[stateFailed]
	fmt.Printf("today (since %s KST): forwarded %d/%d, sent %d/%d\n",
		since.Format("2006-01-02 15:04"), forwarded, cfg.DailyTotal, sent, cfg.DailySendCap)
	states := make([]string, 0, len(byState))
	for k := range byState {
		states = append(states, k)
	}
	sort.Strings(states)
	for _, k := range states {
		fmt.Printf("  %-10s %d\n", k, byState[k])
	}
	senders, err := st.AllSenders(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("\n%-15s %-10s %-9s %-24s %s\n", "number", "issue", "today", "state", "since")
	for _, s := range senders {
		var flags []string
		if s.Blocked {
			flags = append(flags, "blocked")
		}
		if s.OptedOut {
			flags = append(flags, "opted-out")
		}
		if !s.AwaitingSince.IsZero() {
			flags = append(flags, "awaiting-reply")
		}
		if len(flags) == 0 {
			flags = append(flags, "-")
		}
		issue := s.IssueIdentifier
		if issue == "" {
			issue = "-"
		}
		fmt.Printf("%-15s %-10s %3d/%-5d %-24s %s\n", s.Masked, issue, bySender[s.Hash], cfg.DailyPerSender,
			strings.Join(flags, ","), s.CreatedAt.In(kst).Format("2006-01-02 15:04"))
	}
	return nil
}

func setBlocked(args []string, blocked bool) error {
	if len(args) != 1 {
		return fmt.Errorf("give exactly one phone number")
	}
	phone, err := normalizePhone(args[0])
	if err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	st, pepper, err := openLocal(cfg)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.SetBlocked(context.Background(), pepper.hash(phone), maskPhone(phone), blocked, time.Now()); err != nil {
		return err
	}
	verb := "unblocked"
	if blocked {
		verb = "blocked"
	}
	fmt.Printf("%s %s\n", verb, maskPhone(phone))
	return nil
}

// mockWebhook sends a webhook signed exactly like the provider's to the
// local relay, so the whole path can be tried before the provider account
// exists. It uses the relay's own settings for the URL and secret.
func mockWebhook(args []string) error {
	fs := flag.NewFlagSet("mock-webhook", flag.ContinueOnError)
	from := fs.String("from", "", "sender number, e.g. 010-1234-5678")
	to := fs.String("to", "", "our number (defaults to LIGHTSOFT_SMS_FROM)")
	body := fs.String("body", "", "message text")
	target := fs.String("target", "", "where to POST (defaults to http://<LIGHTSOFT_SMS_ADDR>/sms/webhook)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *from == "" || *body == "" {
		return fmt.Errorf("--from and --body are required")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if len(cfg.WebhookSecrets) == 0 || cfg.WebhookURL == "" {
		return fmt.Errorf("LIGHTSOFT_SMS_WEBHOOK_SECRET and LIGHTSOFT_SMS_WEBHOOK_URL must be set")
	}
	dest := *to
	if dest == "" {
		dest = cfg.FromNumber
	}
	idb := make([]byte, 8)
	_, _ = rand.Read(idb)
	form := url.Values{
		"MessageId": {"MGmock" + hex.EncodeToString(idb)},
		"AccountId": {"ACmock"},
		"From":      {"+82" + strings.TrimPrefix(normalizeLoose(*from), "0")},
		"To":        {"+82" + strings.TrimPrefix(normalizeLoose(dest), "0")},
		"Direction": {"inbound"},
		"Type":      {"sms"},
		"Subject":   {""},
		"Body":      {*body},
		"Status":    {"received"},
		"NumMedia":  {"0"},
		"Timestamp": {time.Now().UTC().Format("2006-01-02T15:04:05.000Z")},
	}
	if *target == "" {
		*target = "http://" + cfg.Addr + PathPrefix + "/webhook"
	}
	req, err := http.NewRequest(http.MethodPost, *target, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Signature", signWebhook(cfg.WebhookSecrets[0], cfg.WebhookURL, form))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	fmt.Printf("%s %s %s\n", form.Get("MessageId"), resp.Status, strings.TrimSpace(string(msg)))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("relay answered %s", resp.Status)
	}
	return nil
}

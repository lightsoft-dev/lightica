package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"sort"
	"strings"
)

// signWebhook computes the provider's X-Signature for a form webhook:
// HMAC-SHA256 over the registered webhook URL followed by every parameter as
// key+value, keys in byte order, no separators; the MAC is base64 encoded.
// (Provider docs: "Webhook signature verification".)
func signWebhook(secret, webhookURL string, form url.Values) string {
	keys := make([]string, 0, len(form))
	for k := range form {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(webhookURL)
	for _, k := range keys {
		for _, v := range form[k] {
			b.WriteString(k)
			b.WriteString(v)
		}
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(b.String()))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

// verifyWebhook accepts the signature if any configured secret produced it.
// Two secrets cover a rotation: the provider invalidates the old secret the
// moment a new one is issued. Both standard and URL-safe base64 spellings of
// the same MAC are accepted; they carry identical bytes.
func verifyWebhook(secrets []string, webhookURL string, form url.Values, got string) bool {
	got = strings.TrimSpace(got)
	if got == "" {
		return false
	}
	gotMAC, err := base64.StdEncoding.DecodeString(got)
	if err != nil {
		gotMAC, err = base64.URLEncoding.DecodeString(got)
		if err != nil {
			gotMAC, err = base64.RawURLEncoding.DecodeString(got)
			if err != nil {
				return false
			}
		}
	}
	ok := false
	for _, s := range secrets {
		want, _ := base64.StdEncoding.DecodeString(signWebhook(s, webhookURL, form))
		// Evaluate every secret so timing does not reveal which one matched.
		if hmac.Equal(want, gotMAC) {
			ok = true
		}
	}
	return ok
}

package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// normalizeLoose turns a Korean phone number in any common spelling
// (+82 10-1234-5678, 010.1234.5678, 01012345678) into its domestic digits
// (01012345678). It does not validate.
func normalizeLoose(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if strings.HasPrefix(strings.TrimSpace(s), "+") || strings.HasPrefix(d, "82") && len(d) >= 11 {
		if strings.HasPrefix(d, "82") {
			d = "0" + d[2:]
		}
	}
	return d
}

// normalizePhone is normalizeLoose plus a plausibility check: a domestic
// number starts with 0 and has 9 to 11 digits. Short codes and foreign numbers
// are rejected; the relay neither answers nor stores them.
func normalizePhone(s string) (string, error) {
	d := normalizeLoose(s)
	if !strings.HasPrefix(d, "0") || len(d) < 9 || len(d) > 11 {
		return "", fmt.Errorf("not a domestic phone number")
	}
	return d, nil
}

// maskPhone keeps the prefix and the last four digits: 010-****-5678.
// This is the only form of the number that reaches Multica.
func maskPhone(d string) string {
	if len(d) < 8 {
		return "****"
	}
	prefix := 3
	if strings.HasPrefix(d, "02") {
		prefix = 2
	}
	return d[:prefix] + "-****-" + d[len(d)-4:]
}

// Pepper keys the sender hash. Without it, a hash of a phone number could be
// reversed by trying every number; with it the hash is only an opaque id.
type Pepper []byte

func (p Pepper) hash(phone string) string {
	m := hmac.New(sha256.New, p)
	m.Write([]byte(phone))
	return hex.EncodeToString(m.Sum(nil))
}

// loadOrCreatePepper reads the pepper file, creating it (0600) on first use.
// Losing it only means every sender starts a new conversation.
func loadOrCreatePepper(path string) (Pepper, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		enc := base64.StdEncoding.EncodeToString(buf) + "\n"
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, err
		}
		if _, err := f.WriteString(enc); err != nil {
			f.Close()
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
		return Pepper(buf), nil
	}
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s must not be readable by group or others (chmod 600)", path)
	}
	buf, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(buf) < 16 {
		return nil, fmt.Errorf("%s is not a base64 key of at least 16 bytes", path)
	}
	return Pepper(buf), nil
}

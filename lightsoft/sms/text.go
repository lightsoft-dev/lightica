package main

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	stopWords  = map[string]bool{"중지": true, "그만": true, "수신거부": true, "수신 거부": true, "stop": true, "unsubscribe": true}
	startWords = map[string]bool{"시작": true, "start": true}
)

// keyword recognises a message that is only an opt-out or opt-in word,
// ignoring case, spaces and trailing punctuation.
func keyword(body string) string {
	k := strings.ToLower(strings.TrimSpace(body))
	k = strings.TrimRightFunc(k, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSpace(r) })
	switch {
	case stopWords[k]:
		return "stop"
	case startWords[k]:
		return "start"
	}
	return ""
}

var (
	// Any spelling of the mention scheme. A comment the relay posts is written
	// with the relay account's authority, so a text message must never be able
	// to @mention an agent or a person.
	mentionSchemeRe = regexp.MustCompile(`(?i)mention\s*:\s*/\s*/`)
	controlRe       = regexp.MustCompile("[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f​-‏‪-‮⁦-⁩]")
)

// inboundComment turns a received text into the comment body the agent
// reads. Markdown is neutralised: the text is shown verbatim inside a fenced
// block whose fence is longer than any backtick run in the text, and the
// mention scheme is broken even inside it.
func inboundComment(body string, maxRunes, numMedia int) string {
	body = controlRe.ReplaceAllString(body, "")
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = mentionSchemeRe.ReplaceAllString(body, "mention-blocked:")
	if r := []rune(body); len(r) > maxRunes {
		body = string(r[:maxRunes]) + " …(이하 생략)"
	}
	fence := "```"
	for strings.Contains(body, fence) {
		fence += "`"
	}
	var b strings.Builder
	b.WriteString("문자 메시지:\n\n")
	b.WriteString(fence + "text\n")
	b.WriteString(strings.TrimSpace(body))
	b.WriteString("\n" + fence)
	if numMedia > 0 {
		b.WriteString("\n\n(사진 등 첨부는 전달되지 않았습니다.)")
	}
	return b.String()
}

var (
	mdLinkRe     = regexp.MustCompile(`\[([^\]\n]+)\]\(([^)\s]+)\)`)
	mdHeadingRe  = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	mdBulletRe   = regexp.MustCompile(`(?m)^\s*[-*+]\s+`)
	mdEmphRe     = regexp.MustCompile(`(\*\*|__|~~)`)
	mdFenceRe    = regexp.MustCompile("(?m)^\\s*```.*$")
	mdTicksRe    = regexp.MustCompile("`+")
	blankLinesRe = regexp.MustCompile(`\n{3,}`)
)

// plainReply turns the agent's comment into message text: Markdown syntax is
// dropped (links keep their label only, so no URL or mention target leaks)
// and the result is cut to maxRunes.
func plainReply(md string, maxRunes int) string {
	s := strings.ReplaceAll(md, "\r\n", "\n")
	s = mdFenceRe.ReplaceAllString(s, "")
	s = mdLinkRe.ReplaceAllString(s, "$1")
	s = mdHeadingRe.ReplaceAllString(s, "")
	s = mdBulletRe.ReplaceAllString(s, "- ")
	s = mdEmphRe.ReplaceAllString(s, "")
	s = mdTicksRe.ReplaceAllString(s, "")
	s = mentionSchemeRe.ReplaceAllString(s, "")
	s = blankLinesRe.ReplaceAllString(s, "\n\n")
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxRunes {
		s = strings.TrimSpace(string(r[:maxRunes-1])) + "…"
	}
	return s
}

// eucKRBytes estimates the provider's length unit: ASCII is one byte, anything
// else two. A message over 90 bytes goes out as a long message (LMS).
func eucKRBytes(s string) int {
	n := 0
	for _, r := range s {
		if r < 0x80 {
			n++
		} else {
			n += 2
		}
	}
	return n
}

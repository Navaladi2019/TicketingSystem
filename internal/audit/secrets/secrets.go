// Package secrets is the write-time secret check of the audit log (ADR-004
// R6, PLAN-005 P5-12a). audit.Append and every *_versions writer call Check on
// a diff before it is stored.
//
// Check walks the diff with patchwalk and rejects, with *ErrSecretInDiff:
//
//   - any value at or below a secret path (a schema's x-nava-secret or
//     writeOnly pointer), however it gets there: a top-level value, a nested
//     member of an add, a replace or a test of a parent object;
//   - a copy or move whose from overlaps a secret path (equal to it, under it,
//     or a parent of it), because it relocates the secret to a path that is not
//     marked secret;
//   - a URL with userinfo (scheme://user[:pass]@host, or the WHATWG-lax
//     spellings of the special schemes such as https:user@host or
//     https:\user@host) in any string value or object key, or spelled across
//     the tokens of a pointer (an op path, a from, or the nested keys of a
//     value), in every domain, ignoring tab, LF and CR and allowing space and
//     form feed in the userinfo, as WHATWG URL parsing does;
//   - on DomainConfig only, a secret-shaped string (AWS access key id, GitHub
//     token, Slack token, PEM block, JWT) in any string value or object key.
//
// A diff whose pointers are too much text to scan (maxPointerText,
// maxRescanText) is refused with jsondiff.ErrTooLarge: every value under a long
// name has that name in its pointer, so a small document can hold a great deal
// of it.
//
// The error, its message and its slog value name the pointer, the op index and
// a fixed reason, never the value. When the offending text is an object key,
// the pointer named is the key's parent, because the key itself is the secret.
//
// Secret paths match token by token; there is no wildcard, so a schema with a
// secret under an array item must list each concrete index the caller wants
// covered.
package secrets

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/patchwalk"
)

// Code is the error code a rejected audit_log write maps to.
const Code = "audit_secret_in_diff"

// Domain is the audit_log domain (ADR-004 R1) of the diff being checked.
type Domain string

// The three audit_log domains.
const (
	DomainRecord Domain = "record"
	DomainConfig Domain = "config"
	DomainAudit  Domain = "audit"
)

// Reason says which rule rejected the diff. It is a fixed vocabulary and safe
// to log.
type Reason string

// Rejection reasons.
const (
	ReasonSecretPath  Reason = "secret_path"
	ReasonSecretFrom  Reason = "copy_from_secret_path"
	ReasonURLUserinfo Reason = "url_userinfo"
	ReasonSecretShape Reason = "secret_shape"
)

// What one Check reads at most of the text that values share with the names
// above them. Above either, it returns jsondiff.ErrTooLarge. The rest of its
// work grows with the length of the diff only, which jsondiff limits.
const (
	// maxPointerText is the total length of the pointers of all values nested
	// in an op's value. The walk builds each one, so it is work even where
	// nothing is scanned. A flat list in a 1 MiB body, "[1,1,...]", has about
	// 10 MiB.
	maxPointerText = 64 << 20
	// maxRescanText is the total length of the names scanned again together
	// with a name below them (scanJoined), which costs far more for each byte:
	// 4 MiB took 13 seconds. Only names with an "@" below a name that ends in
	// ":" count, so ordinary data has next to none.
	maxRescanText = 512 << 10
)

// ErrSecretInDiff is the rejection. It never holds the secret.
type ErrSecretInDiff struct {
	// Path is the pointer the secret was found at (for a secret object key,
	// the key's parent).
	Path patchwalk.Pointer
	// Op is the index of the op in the patch.
	Op int
	// Reason is the rule that matched.
	Reason Reason
}

func (e *ErrSecretInDiff) Error() string {
	return fmt.Sprintf("%s: %s at %q (op %d)", Code, e.Reason, string(e.Path), e.Op)
}

// Code returns the API error code, audit_secret_in_diff.
func (e *ErrSecretInDiff) Code() string { return Code }

// LogValue makes a logged error carry the code, path, op and reason only.
func (e *ErrSecretInDiff) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("code", Code),
		slog.String("path", string(e.Path)),
		slog.Int("op", e.Op),
		slog.String("reason", string(e.Reason)),
	)
}

// ErrInvalidInput is wrapped when Check is called with an unknown domain or an
// invalid secret path: a caller bug, not a client error.
var ErrInvalidInput = errors.New("secrets: invalid input")

// userinfoURL matches a URL with userinfo: a scheme, then the text before the
// host, then userinfo with no "/", "?" or "#" before the "@", so
// "https://host/@user" does not match.
//
// For any scheme the text before the host is "://". The special schemes of the
// WHATWG URL standard (http, https, ws, wss, ftp, file) are parsed laxly by
// browsers and Node: after the ":" any run of "/" or "\", none included, comes
// before the authority, so "https:u:p@h", "https:/u:p@h", "https:\u:p@h" and
// "https:///u:p@h" all carry userinfo. Percent-encoded slashes ("%2F", "%5C")
// count too. For them the scheme must not continue a longer scheme name
// ("xhttps:" is not special), and the lax form applies to them only, so
// "mailto:a@b" and "urn:x:a@b" still pass.
//
// Tab, LF and CR may sit anywhere in either form, because the WHATWG URL
// parser strips them anywhere in a URL: "ht\ttps:/\t/u:p@h" is
// "https://u:p@h" and "s\t3://u:p@h" is "s3://u:p@h" (TICK-495). Inside a
// generic scheme name they matter when the run after one starts with a digit,
// "+", "." or "-", which cannot start a scheme on its own. Space and form feed
// may sit in the userinfo, which WHATWG keeps percent-encoded:
// "https://u:p x@h" carries userinfo too.
// The pattern runs on the text as given rather than on the text with tab, LF
// and CR removed, so a tab, LF or CR before a special scheme still ends the
// word before it: "note\nhttps:u:p@h" is caught, though removing the LF would
// make the scheme "notehttps:".
var userinfoURL = regexp.MustCompile(`(?i)[a-z](?:` + urlWS + `[a-z0-9+.\-])*` + urlWS + `:` + urlWS + `/` + urlWS + `/[^/?#@]*@` +
	`|(?:^|[^a-z0-9+.\-])(?:` + spaced("https") + `|` + spaced("http") + `|` + spaced("wss") + `|` + spaced("ws") +
	`|` + spaced("ftp") + `|` + spaced("file") + `)` + urlWS +
	`:(?:[/\\\t\r\n]|` + spaced("%2f") + `|` + spaced("%5c") + `)*[^/?#@]*@`)

// urlWS matches what the WHATWG URL parser strips anywhere in a URL: ASCII
// tab, LF and CR.
const urlWS = `[\t\r\n]*`

// spaced returns a pattern for lit with urlWS allowed between its characters.
// lit must hold no regexp metacharacters.
func spaced(lit string) string {
	return strings.Join(strings.Split(lit, ""), urlWS)
}

// secretShape matches the secret shapes ADR-004 R6 names (RFC-008 D7).
var secretShape = regexp.MustCompile(
	`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b` + // AWS access key id
		`|\bgh[pousr]_[A-Za-z0-9]{36,}` + // GitHub token
		`|\bgithub_pat_[A-Za-z0-9_]{22,}` + // GitHub fine-grained token
		`|\bxox[abposr]-[A-Za-z0-9-]{10,}` + // Slack token
		`|-----BEGIN [A-Z0-9 ]*-----` + // PEM block
		`|\beyJ[A-Za-z0-9_-]{2,}\.[A-Za-z0-9_-]{2,}\.[A-Za-z0-9_-]*`, // JWT
)

// Check rejects diff when it carries a secret (see the package doc). It
// returns *ErrSecretInDiff for a secret, an error wrapping jsondiff.ErrTooLarge
// for a diff that costs too much to check or is nested deeper than
// patchwalk.MaxDepth, one wrapping patchwalk.ErrMalformed for a diff it cannot
// walk completely, too deep included, and one wrapping ErrInvalidInput for a
// bad domain or secret path.
func Check(diff []byte, secretPaths []patchwalk.Pointer, domain Domain) error {
	switch domain {
	case DomainRecord, DomainConfig, DomainAudit:
	default:
		return fmt.Errorf("%w: unknown domain", ErrInvalidInput)
	}
	for i, p := range secretPaths {
		if err := p.Validate(); err != nil {
			return fmt.Errorf("%w: secret path %d: %w", ErrInvalidInput, i, err)
		}
	}
	shapes := domain == DomainConfig
	var opPath patchwalk.Pointer // its names are scanned already
	var passed []string          // the tokens of the path or from scanned last
	var pointerText, rescanText int
	err := patchwalk.Walk(diff, func(op patchwalk.Op, ptr patchwalk.Pointer, v json.RawMessage) error {
		reject := func(at patchwalk.Pointer, r Reason) error {
			return &ErrSecretInDiff{Path: at, Op: op.Index, Reason: r}
		}
		joined := func(segs []string) error {
			r, n, bad := scanJoined(segs, maxRescanText-rescanText)
			rescanText += n
			switch {
			case rescanText > maxRescanText:
				return tooLarge(op.Index)
			case bad:
				return reject(patchwalk.FromSegments(segs[:len(segs)-1]), r)
			}
			return nil
		}
		switch op.Field {
		case patchwalk.FieldPath, patchwalk.FieldFrom:
			// Every key the pointer names is client text: scan each one, but for
			// the leading ones it shares with the pointer checked before it.
			// Those have passed, alone and joined. An update has one op for each
			// value, all with the same names above.
			segs := ptr.Segments()
			shared := 0
			for shared < min(len(segs), len(passed)) && segs[shared] == passed[shared] {
				shared++
			}
			for i := shared; i < len(segs); i++ {
				if r, bad := scan(segs[i], shapes); bad {
					return reject(patchwalk.FromSegments(segs[:i]), r)
				}
			}
			for i := shared; i < len(segs); i++ {
				if err := joined(segs[:i+1]); err != nil {
					return err
				}
			}
			passed = segs
			if op.Field == patchwalk.FieldPath {
				opPath = ptr
			}
			if op.Field == patchwalk.FieldFrom {
				for _, s := range secretPaths {
					if ptr.HasPrefix(s) || s.HasPrefix(ptr) {
						return reject(ptr, ReasonSecretFrom)
					}
				}
			}
		case patchwalk.FieldValue:
			if slices.ContainsFunc(secretPaths, ptr.HasPrefix) {
				return reject(ptr, ReasonSecretPath)
			}
			// The op path's own names were scanned on its FieldPath visit. Below
			// it, a member key is the last token of its pointer.
			if ptr != opPath {
				if pointerText += len(ptr); pointerText > maxPointerText {
					return tooLarge(op.Index)
				}
				segs := ptr.Segments()
				if r, bad := scan(segs[len(segs)-1], shapes); bad {
					return reject(patchwalk.FromSegments(segs[:len(segs)-1]), r)
				}
				// Nested keys can spell a URL between them:
				// {"https:":{"":{"u:p@h":1}}}.
				if err := joined(segs); err != nil {
					return err
				}
			}
			if len(v) > 0 && v[0] == '"' {
				var s string
				if err := json.Unmarshal(v, &s); err != nil {
					return fmt.Errorf("%w: op %d: undecodable string", patchwalk.ErrMalformed, op.Index)
				}
				if r, bad := scan(s, shapes); bad {
					return reject(ptr, r)
				}
			}
		}
		return nil
	})
	if errors.Is(err, patchwalk.ErrTooDeep) {
		return fmt.Errorf("secrets: %w: %w", jsondiff.ErrTooLarge, err)
	}
	return err
}

// tooLarge is the error for a diff that costs too much to check. It names no
// pointer: the diff holds no secret that Check has seen.
func tooLarge(op int) error {
	return fmt.Errorf("secrets: op %d: too much text to check: %w", op, jsondiff.ErrTooLarge)
}

// slashes are the characters userinfoURL allows between the ":" of a scheme
// and the userinfo, with those of "%2f" and "%5c".
const slashes = "/\\\t\r\n%25fFcC"

// scanJoined looks for a URL that is spelled across the tokens of a pointer
// and ends in the last one, so "/https://u:p@h" ("https:", "", "u:p@h") is
// caught. It scans both the escaped pointer and the unescaped join of its
// tokens, so a key holding a "/" ("https:/" then "u:p@h", escaped
// "/https:~1/u:p@h") is caught too. The caller has scanned the last token by
// itself, and calls scanJoined for every shorter prefix of the pointer first.
//
// It reads only the tokens such a URL can lie in, and finds what a scan of the
// whole pointer would find:
//   - userinfoURL ends at an "@", so the last token has one;
//   - the userinfo holds no "/", so it starts in the last token;
//   - before it come only slashes, then the ":" of the scheme. A scheme holds
//     no "/" either, so it lies in one token: the last one, or the nearest
//     that is more than slashes, and then only if that token ends in ":" and
//     slashes.
//
// The secret shapes hold no "/", so the scan of each token finds them.
//
// The parent of the last token never holds the userinfo, so it is safe to name.
//
// n is the length of the tokens before the last that it has to scan. When that
// is above budget it scans nothing.
func scanJoined(segs []string, budget int) (r Reason, n int, bad bool) {
	last := len(segs) - 1
	if !strings.Contains(segs[last], "@") {
		return "", 0, false
	}
	start := last - 1
	for start >= 0 && strings.Trim(segs[start], slashes) == "" {
		start--
	}
	if start < 0 || !strings.HasSuffix(strings.TrimRight(segs[start], slashes), ":") {
		start = last // the scheme can only be in the last token
	}
	for _, s := range segs[start:last] {
		n += 1 + len(s)
	}
	if n > budget {
		return "", n, false
	}
	if start < last || strings.ContainsAny(segs[last], "/~") {
		if r, bad := scan(string(patchwalk.FromSegments(segs[start:])), false); bad {
			return r, n, true
		}
	}
	if start == last {
		return "", n, false // unescaped, it is the scan the caller has made
	}
	r, bad = scan("/"+strings.Join(segs[start:], "/"), false)
	return r, n, bad
}

// scan is every match Check makes: on a value, a key, a pointer token and both
// joined pointer texts. Every userinfoURL match ends at an "@"; to look for one
// first costs next to nothing.
func scan(s string, shapes bool) (Reason, bool) {
	if strings.Contains(s, "@") && userinfoURL.MatchString(s) {
		return ReasonURLUserinfo, true
	}
	if shapes && secretShape.MatchString(s) {
		return ReasonSecretShape, true
	}
	return "", false
}

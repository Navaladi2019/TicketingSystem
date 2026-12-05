package numbering

import "strings"

// NextSet is the character set of the variable token right after a literal
// head (ADR-005 §3.3, TA-1): what the shorter of two heads can continue
// with.
type NextSet int

const (
	// NextDigit is a date part or {seq:N}: 0-9.
	NextDigit NextSet = iota
	// NextCode is a field token: a code of A-Z and 0-9 (§3.4).
	NextCode
)

// contains reports whether the set holds c.
func (n NextSet) contains(c byte) bool {
	if n == NextCode {
		return isCodeChar(c)
	}
	return isDigit(c)
}

// Head is an epoch's literal head and the character set of the token after
// it: what the disjointness rule compares (DisjointHeads).
type Head struct {
	// Text is the literal head (LiteralHead).
	Text string
	// Next is the set of the first variable token after Text.
	Next NextSet
}

// LiteralHead is the literal text of c before its first variable token, with
// {prefix} resolved to prefix (ADR-005 §3.3): "INC-" for {prefix}-{yyyy}…
// under INC, "INC" for the default. It is what numbering_epochs stores per
// epoch (S18).
func (c Compiled) LiteralHead(prefix string) (string, error) {
	h, err := c.HeadOf(prefix)
	return h.Text, err
}

// HeadOf is c's literal head with the character set of the token after it
// (N1, P6-03 review): a date part or {seq:N} continues with a digit, a
// field token with a code character.
func (c Compiled) HeadOf(prefix string) (Head, error) {
	ct, err := c.check()
	if err != nil {
		return Head{}, err
	}
	return ct.head(prefix), nil
}

// head is HeadOf on checked tokens. The leading-{prefix} rule puts
// {prefix} first, and there is always a {seq:N}, so a literal head is
// always followed by a variable token: a date part, {seq:N} or a field.
func (ct compiled) head(prefix string) Head {
	var b strings.Builder
	for _, t := range ct.tokens {
		switch t.kind {
		case tokPrefix:
			b.WriteString(prefix)
		case tokLiteral:
			b.WriteString(t.text)
		case tokField:
			return Head{Text: b.String(), Next: NextCode}
		default:
			return Head{Text: b.String(), Next: NextDigit}
		}
	}
	return Head{Text: b.String(), Next: NextDigit}
}

// Disjoint reports whether two epochs a and b of one type, whose prefix is
// prefix, can never render the same number (ADR-005 §3.3, TA-1); a publish
// is refused unless the new epoch is disjoint from every other epoch of the
// type, epoch 0 included.
//
// Let s be the shorter literal head and l the longer. They are disjoint when
// s is not a prefix of l (the numbers differ inside both heads), or when the
// character at len(s) in l is outside the character set of the token after
// s: digits for a date part or {seq:N}, A-Z and 0-9 for a field token.
// Equal heads are never disjoint, nor are a and b with the same compiled
// template. Disjoint is sound, not complete: it refuses some pairs that
// could not clash (TA-1 trades that for a rule a tenant admin can read). A
// Compiled that fails its own check is never disjoint.
func Disjoint(a, b Compiled, prefix string) bool {
	ha, err := a.HeadOf(prefix)
	if err != nil {
		return false
	}
	hb, err := b.HeadOf(prefix)
	if err != nil {
		return false
	}
	return DisjointHeads(ha, hb)
}

// DisjointHeads is Disjoint on two heads (HeadOf): a publish compares the new
// epoch's head with the heads of the type's other epochs, whose text
// numbering_epochs stores, with no template to recompile. The rule is the
// one Disjoint documents.
func DisjointHeads(a, b Head) bool {
	s, l := a, b
	if len(s.Text) > len(l.Text) {
		s, l = l, s
	}
	if !strings.HasPrefix(l.Text, s.Text) {
		return true
	}
	if len(l.Text) == len(s.Text) {
		return false
	}
	// The shorter template continues with a character of s.Next only.
	return !s.Next.contains(l.Text[len(s.Text)])
}

package main

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"log"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// currentHash retrieves the hash of current HEAD via git.
func currentHash() (string, error) {
	all, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		return "", err
	}
	h := string(all)
	if i := strings.Index(h, "\n"); i > 0 {
		h = h[:i]
	}
	return h, nil
}

// hashFuncFor returns the hash function that git used to produce the given full
// length object name.
func hashFuncFor(name string) (func() hash.Hash, error) {
	switch len(name) {
	case hex.EncodedLen(sha1.Size):
		return sha1.New, nil
	case hex.EncodedLen(sha256.Size):
		return sha256.New, nil
	default:
		return nil, fmt.Errorf("unknown hash function for object name %q", name)
	}
}

// extractMessage returns only the message portion of a commit object.
func extractCommitMessage(obj []byte) ([]byte, error) {
	_, after, ok := bytes.Cut(obj, []byte("\n\n"))
	if !ok {
		return nil, fmt.Errorf("no \\n\\n found in %q", obj)
	}
	msg := after
	return msg, nil
}

// signatureRx matches the signature headers of a commit object, including their
// continuation lines.
var signatureRx = regexp.MustCompile(`(?m)^gpgsig(-sha256)? .*\n( .*\n)*`)

// cutSignature returns the commit object without any signature headers, and
// reports whether there were any.
func cutSignature(obj []byte) (unsigned []byte, found bool) {
	header, msg, _ := bytes.Cut(obj, []byte("\n\n"))
	header = append(bytes.Clone(header), '\n')
	unsigned = signatureRx.ReplaceAll(header, nil)
	found = len(unsigned) != len(header)
	return append(append(unsigned, '\n'), msg...), found
}

// signsCommits reports whether git is configured to sign new commits.
func signsCommits() (bool, error) {
	out, err := exec.Command("git", "config", "--type=bool", "--default=false", "--get", "commit.gpgsign").Output()
	if err != nil {
		return false, fmt.Errorf("reading commit.gpgsign: %w", err)
	}
	return strconv.ParseBool(strings.TrimSpace(string(out)))
}

// date is a git date.
type date struct {
	n  int64 // unix seconds
	tz string
}

func (d date) String() string { return fmt.Sprintf("%d %s", d.n, d.tz) }

var (
	authorDateRx    = regexp.MustCompile(`(?m)^author.+> (.+)`)
	committerDateRx = regexp.MustCompile(`(?m)^committer.+> (.+)`)
)

// getDate parses out a date from a git header (or blob with a header
// following the size and null byte). It returns the date and index
// that the unix seconds begins at within h.
func getDate(h []byte, rx *regexp.Regexp) (d date, idx int) {
	m := rx.FindSubmatchIndex(h)
	if m == nil {
		log.Fatalf("Failed to match %s in %q", rx, h)
	}
	v := string(h[m[2]:m[3]])
	space := strings.Index(v, " ")
	if space < 0 {
		log.Fatalf("unexpected date %q", v)
	}
	n, err := strconv.ParseInt(v[:space], 10, 64)
	if err != nil {
		log.Fatalf("unexpected date %q", v)
	}
	return date{n, v[space+1:]}, m[2]
}

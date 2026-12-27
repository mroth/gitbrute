package main

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"fmt"
	"hash"
	"strconv"
	"strings"
	"testing"
)

const testObj = `tree a9285ff39f402c54a739037ccae28d81e91bcb56
parent 029691b990bcc859f0f07036e48d2c7f8f2cb329
author Roland Illig <roland@fake.test> 1640342275 +0100
committer Brad Fitzpatrick <brad@fake.test> 1640377083 -0800

Lowercase the prefix from the command line

Previously, running gitbrute with an uppercase hex prefix had resulted
in an endless loop.
`
const testPrefix = "1234567890"
const testTS = 1641066267

var testObjBytes = []byte(testObj)

// Realistic approximation of what Solve does for benchmarking purposes,
// breaking out the check step so we can treat it as a RunParallel iteration,
// and continuing regardless of whether a match is found.
func BenchmarkSolveParallel(b *testing.B) {
	ctx := context.Background()

	b.RunParallel(func(pb *testing.PB) {
		c := newChecker(testObjBytes, testPrefix, testTS, sha1.New)
		genf := Explorer(0, 4)

		for pb.Next() {
			select {
			case <-ctx.Done():
				// will never happen, but want to include the select in bench
				b.Fatal(ctx.Err())
			default:
				t := genf()
				_, _ = c.check(t)
			}
		}
	})

	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "ops/sec")
}

// benchmark just the comparison portion, removing any overhead from candidate
// generation and worker coordination.
func BenchmarkCheck(b *testing.B) {
	b.SetBytes(int64(len(testObjBytes)))

	c := newChecker(testObjBytes, testPrefix, testTS, sha1.New)
	t := try{10, 10}
	for b.Loop() {
		c.check(t)
	}
}

// benchmark just the comparison portion, removing any overhead from candidate
// generation and worker coordination.
func BenchmarkCheckParallel(b *testing.B) {
	b.SetBytes(int64(len(testObjBytes)))

	b.RunParallel(func(pb *testing.PB) {
		c := newChecker(testObjBytes, testPrefix, testTS, sha1.New)
		t := try{10, 10}
		for pb.Next() {
			_, _ = c.check(t)
		}
	})
}

// benchmark how the cost of a check scales with the size of the commit message,
// which follows the dates and so must be hashed for every try.
func BenchmarkCheckMessageSize(b *testing.B) {
	header, _, ok := strings.Cut(testObj, "\n\n")
	if !ok {
		b.Fatal("testObj has no message")
	}

	for _, size := range []int{0, 256, 1024, 4096} {
		b.Run(fmt.Sprintf("size=%d", size), func(b *testing.B) {
			obj := []byte(header + "\n\n" + strings.Repeat("x", size))
			c := newChecker(obj, testPrefix, testTS, sha1.New)
			t := try{10, 10}
			for b.Loop() {
				c.check(t)
			}
		})
	}
}

var testHashes = []struct {
	name    string
	newHash func() hash.Hash
}{
	{"sha1", sha1.New},
	{"sha256", sha256.New},
}

// benchmark a check with each of the supported hash functions.
func BenchmarkCheckHash(b *testing.B) {
	for _, h := range testHashes {
		b.Run("hash="+h.name, func(b *testing.B) {
			c := newChecker(testObjBytes, testPrefix, testTS, h.newHash)
			t := try{10, 10}
			for b.Loop() {
				c.check(t)
			}
		})
	}
}

// Verify that resuming from a saved state is equivalent to hashing the entire
// object, for every alignment of the dates relative to the hash block size.
func Test_checker_check(t *testing.T) {
	for _, h := range testHashes {
		t.Run(h.name, func(t *testing.T) {
			testCheckerCheck(t, h.newHash)
		})
	}
}

func testCheckerCheck(t *testing.T, newHash func() hash.Hash) {
	// visit author dates out of order and repeatedly, to cover state reuse
	tries := []try{{0, 0}, {3, 7}, {7, 3}, {500, 7}, {7, 500}, {0, 0}}

	for _, name := range []string{"Roland", "Brad"} { // author, committer
		for pad := range newHash().BlockSize() {
			obj := strings.Replace(testObj, name, name+strings.Repeat("x", pad), 1)
			c := newChecker([]byte(obj), testPrefix, testTS, newHash)

			for _, tr := range tries {
				wantObj := strings.NewReplacer(
					"1640342275", strconv.Itoa(testTS-tr.authorBehind),
					"1640377083", strconv.Itoa(testTS-tr.commitBehind),
				).Replace(obj)
				h := newHash()
				h.Write(fmt.Appendf(nil, "commit %d\x00%s", len(wantObj), wantObj))
				want := h.Sum(nil)

				c.wantPrefix = want
				if _, ok := c.check(tr); !ok {
					t.Errorf("%s name padded by %d: check(%+v) hashed to %x, want %x", name, pad, tr, c.sumBuf, want)
				}
			}
		}
	}
}

func Test_checker_matches(t *testing.T) {
	sum := sha1.Sum([]byte("test"))
	hexSum := fmt.Sprintf("%x", sum)

	for n := 1; n <= len(hexSum); n++ {
		prefix := hexSum[:n]
		// differs from prefix in only the final digit
		digit, _ := strconv.ParseUint(prefix[n-1:], 16, 8)
		wrong := prefix[:n-1] + strconv.FormatUint(digit^1, 16)

		tests := []struct {
			prefix string
			want   bool
		}{
			{prefix, true},
			{strings.ToUpper(prefix), true},
			{wrong, false},
		}
		for _, tt := range tests {
			c := newChecker(testObjBytes, tt.prefix, testTS, sha1.New)
			if got := c.matches(sum[:]); got != tt.want {
				t.Errorf("prefix %q: matches(%s) = %v, want %v", tt.prefix, hexSum, got, tt.want)
			}
		}
	}
}

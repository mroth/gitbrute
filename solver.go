package main

import (
	"bytes"
	"context"
	"encoding"
	"encoding/hex"
	"fmt"
	"hash"
	"log"
	"strconv"
	"time"
)

func Solve(obj []byte, prefix string, newHash func() hash.Hash) solution {
	startUnix := time.Now().Unix() // ts to begin looking for matching commits

	// NOTE: parentCtx could be extended to take a ctx in Solve function args to
	// allow for external cancellation, but if doing so we'll also need to modify
	// the exit path and function signature to allow for the possibility of error
	// on a timeout.
	parentCtx := context.Background()
	ctx, cancelWorkers := context.WithCancel(parentCtx)

	winner := make(chan solution)
	explorers := splitExplore(*cpu)
	for _, exf := range explorers {
		c := newChecker(obj, prefix, startUnix, newHash)
		go solver(ctx, exf, c, winner)
	}

	w := <-winner
	cancelWorkers()
	return w
}

func solver(ctx context.Context, exf exploreFunc, c checker, winner chan<- solution) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
			t := exf() // next value from explore generator
			if s, ok := c.check(t); ok {
				winner <- s
				return
			}
		}
	}
}

type solution struct {
	author, committer date
}

// try is a pair of seconds behind now to brute force, looking for a
// matching commit.
type try struct {
	commitBehind int
	authorBehind int
}

type checker struct {
	wantPrefix []byte // desired prefix, zero padded to a whole byte
	lastMask   byte   // significant bits in final byte of wantPrefix
	startUnix  int64  // time to begin search at

	blob                   []byte // storage for mutating obj in place
	authorDate, commitDate date   // original dates extracted from git header
	adatei, cdatei         int    // index of date location in blob
	sumBuf                 []byte // reusable buffer for digest storage

	// Everything before the block containing the committer date varies only by
	// author date, so its hash state is computed once per author date and then
	// resumed for each committer date. Exploring n tries visits only ~sqrt(n)
	// author dates, so nearly every try can resume from a saved state.
	hasher       resumableHash
	resumei      int      // index in blob to resume hashing from, block aligned
	authorStates [][]byte // saved states of blob[:resumei], by authorBehind
}

// resumableHash is a hash that can save and restore its internal state, as
// implemented by the hashes in the standard library.
type resumableHash interface {
	hash.Hash
	encoding.BinaryMarshaler
	encoding.BinaryUnmarshaler
}

func newChecker(obj []byte, prefix string, startUnix int64, newHash func() hash.Hash) checker {
	// an odd number of hex digits leaves only half of the final byte significant
	lastMask := byte(0xff)
	if len(prefix)%2 != 0 {
		prefix += "0"
		lastMask = 0xf0
	}
	wantPrefix, err := hex.DecodeString(prefix)
	if err != nil {
		log.Fatalf("invalid prefix: %v", err)
	}

	blob := fmt.Appendf(nil, "commit %d\x00%s", len(obj), obj)
	authorDate, adatei := getDate(blob, authorDateRx)
	commitDate, cdatei := getDate(blob, committerDateRx)

	hasher := newHash().(resumableHash)

	return checker{
		wantPrefix: wantPrefix,
		lastMask:   lastMask,
		startUnix:  startUnix,
		blob:       blob,
		authorDate: authorDate,
		commitDate: commitDate,
		adatei:     adatei,
		cdatei:     cdatei,
		sumBuf:     make([]byte, hasher.Size()),
		hasher:     hasher,
		resumei:    cdatei - cdatei%hasher.BlockSize(),
	}
}

func (c *checker) check(t try) (newdate solution, ok bool) {
	for len(c.authorStates) <= t.authorBehind {
		c.authorStates = append(c.authorStates, c.authorState(len(c.authorStates)))
	}

	// mutate blob in place, reusing structures to avoid allocation
	newdate.author = date{c.startUnix - int64(t.authorBehind), c.authorDate.tz}
	newdate.committer = date{c.startUnix - int64(t.commitBehind), c.commitDate.tz}
	strconv.AppendInt(c.blob[:c.adatei], newdate.author.n, 10) // may extend past resumei
	strconv.AppendInt(c.blob[:c.cdatei], newdate.committer.n, 10)

	if err := c.hasher.UnmarshalBinary(c.authorStates[t.authorBehind]); err != nil {
		panic(err) // unreachable, state was saved by the same hasher
	}
	c.hasher.Write(c.blob[c.resumei:])
	sum := c.hasher.Sum(c.sumBuf[:0])
	return newdate, c.matches(sum)
}

// matches reports whether sum begins with the desired prefix.
func (c *checker) matches(sum []byte) bool {
	last := len(c.wantPrefix) - 1
	return bytes.HasPrefix(sum, c.wantPrefix[:last]) &&
		sum[last]&c.lastMask == c.wantPrefix[last]
}

// authorState returns the saved hash state of blob[:resumei] for the author date
// that is authorBehind seconds before startUnix. It overwrites the author date
// in blob.
func (c *checker) authorState(authorBehind int) []byte {
	strconv.AppendInt(c.blob[:c.adatei], c.startUnix-int64(authorBehind), 10)
	c.hasher.Reset()
	c.hasher.Write(c.blob[:c.resumei])
	state, err := c.hasher.MarshalBinary()
	if err != nil {
		panic(err) // unreachable, standard library hashes can always be marshaled
	}
	return state
}

package main

import (
	"crypto/sha1"
	"crypto/sha256"
	"strings"
	"testing"
)

func Test_hashFuncFor(t *testing.T) {
	tests := []struct {
		name     string
		objName  string
		wantSize int
		wantErr  bool
	}{
		{"sha1", strings.Repeat("a", 40), sha1.Size, false},
		{"sha256", strings.Repeat("a", 64), sha256.Size, false},
		{"abbreviated", strings.Repeat("a", 7), 0, true},
		{"empty", "", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			newHash, err := hashFuncFor(tt.objName)
			if (err != nil) != tt.wantErr {
				t.Fatalf("hashFuncFor(%q) error = %v, wantErr %v", tt.objName, err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got := newHash().Size(); got != tt.wantSize {
				t.Errorf("hashFuncFor(%q) hash size = %d, want %d", tt.objName, got, tt.wantSize)
			}
		})
	}
}

func Test_cutSignature(t *testing.T) {
	const (
		header = "tree a9285ff\nauthor A <a@fake.test> 1 +0000\ncommitter A <a@fake.test> 1 +0000\n"
		sig    = " -----BEGIN SSH SIGNATURE-----\n \n dGVzdA==\n -----END SSH SIGNATURE-----\n"
		msg    = "\nsubject\n\ngpgsig in body\n indented\n"
	)
	tests := []struct {
		name      string
		obj       string
		want      string
		wantFound bool
	}{
		{"unsigned", header + msg, header + msg, false},
		{"signed", header + "gpgsig" + sig + msg, header + msg, true},
		{"signed sha256", header + "gpgsig-sha256" + sig + msg, header + msg, true},
		{"followed by header", header + "gpgsig" + sig + "x-other y\n" + msg, header + "x-other y\n" + msg, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found := cutSignature([]byte(tt.obj))
			if string(got) != tt.want || found != tt.wantFound {
				t.Errorf("cutSignature() = %q, %v, want %q, %v", got, found, tt.want, tt.wantFound)
			}
		})
	}
}

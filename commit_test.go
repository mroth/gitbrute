package main

import "testing"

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

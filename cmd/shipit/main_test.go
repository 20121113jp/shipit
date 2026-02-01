package main

import (
	"testing"
)

func TestVerifyGitHubSignatureEmptySecret(t *testing.T) {
	body := []byte("payload")
	if !verifyGitHubSignature([]byte(""), body, "") {
		t.Fatalf("expected true when secret empty")
	}
}

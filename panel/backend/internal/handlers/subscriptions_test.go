package handlers

import (
	"strings"
	"testing"
)

func TestNormalizeAllowsEmptyTitle(t *testing.T) {
	req := subscriptionRequest{Name: "   "}
	if msg := req.normalize(443); msg != "" {
		t.Fatalf("empty title must be allowed, got %q", msg)
	}
	if req.Name != "" {
		t.Fatalf("title should be trimmed to empty, got %q", req.Name)
	}
}

func TestNormalizeRejectsTooLongTitle(t *testing.T) {
	req := subscriptionRequest{Name: strings.Repeat("x", 129)}
	if msg := req.normalize(443); msg == "" {
		t.Fatal("title over 128 chars must be rejected")
	}
}

func TestDefaultProxyTitle(t *testing.T) {
	got := defaultProxyTitle(443, "a1b2c3d4e5f6")
	if got != "پروکسی 443-a1b2c3" {
		t.Fatalf("unexpected default title %q", got)
	}
}

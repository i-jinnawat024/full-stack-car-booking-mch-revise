package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRunRejectsBadUsageBeforeConnecting(t *testing.T) {
	env := func(k string) string {
		if k == "DATABASE_URL" {
			return "postgres://nobody@127.0.0.1:1/none"
		}
		return ""
	}
	for _, args := range [][]string{nil, {}, {"down"}, {"up", "extra"}, {"status", "-v"}, {"UP"}} {
		err := run(context.Background(), args, env, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "usage") {
			t.Errorf("%v: %v", args, err)
		}
	}
	err := run(context.Background(), []string{"up"}, func(string) string { return "" }, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL is required") {
		t.Errorf("no url: %v", err)
	}
	// an unreachable database is a clear error, not a hang
	ctx, cancel := context.WithTimeout(context.Background(), 20e9)
	defer cancel()
	if err := run(ctx, []string{"status"}, env, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "connect") {
		t.Errorf("unreachable: %v", err)
	}
}

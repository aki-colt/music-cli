package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	v1 "musiccli/api/v1"
	"musiccli/provider"
)

func run(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	exit := Run(context.Background(), args, &out, &errOut, nil)
	return exit, out.String(), errOut.String()
}

func TestHelpDoesNotExposeTagMutation(t *testing.T) {
	exit, stdout, stderr := run("--help")
	for _, expected := range []string{"tags list | get", "tags search", "collections add|remove", "history recent|top"} {
		if !strings.Contains(stdout, expected) {
			t.Fatalf("help missing %q", expected)
		}
	}
	if exit != 0 || stderr != "" || strings.Contains(stdout, "tags add") {
		t.Fatalf("unexpected help result: %d %s", exit, stderr)
	}
}

func TestEmptyRegistryDoesNotReturnInventedProviders(t *testing.T) {
	exit, stdout, stderr := run("platforms", "list", "--json")
	if exit != 0 || stderr != "" || !strings.Contains(stdout, `"items":[]`) {
		t.Fatalf("%d %s %s", exit, stdout, stderr)
	}
}

func TestNoAdapterReturnsJSONErrorOnStderr(t *testing.T) {
	exit, stdout, stderr := run("tracks", "get", "example:track:42", "--json")
	var result v1.Envelope
	if err := json.Unmarshal([]byte(stderr), &result); err != nil {
		t.Fatal(err)
	}
	if exit != 4 || stdout != "" || result.OK || result.SchemaVersion != v1.Version ||
		result.Provider != "example" || result.Error == nil || result.Error.Code != v1.NotConfiguredCode {
		t.Fatalf("%d %s %s", exit, stdout, stderr)
	}
}

func TestValidationRunsBeforeAnyAdapter(t *testing.T) {
	for _, item := range []struct {
		args []string
		code string
	}{
		{[]string{"tracks", "get", "example:tag:42"}, "INVALID_ID"},
		{[]string{"tags", "search", "one:tag:1", "two:tag:2"}, "INVALID_ARGUMENT"},
		{[]string{"tags", "add", "one:tag:1"}, "USAGE"},
		{[]string{"catalog", "search", "q", "--limit", "0"}, "INVALID_ARGUMENT"},
		{[]string{"history", "recent", "--since", "yesterday"}, "INVALID_ARGUMENT"},
	} {
		exit, stdout, stderr := run(append(item.args, "--json")...)
		if stdout != "" || exit != 2 || !strings.Contains(stderr, item.code) {
			t.Fatalf("%v: %d %s %s", item.args, exit, stdout, stderr)
		}
	}
}

type statusProvider struct{}

func (statusProvider) Info(ctx context.Context) (v1.ProviderInfo, error) {
	return v1.ProviderInfo{ID: "vendor", Capabilities: map[v1.Capability]v1.Status{
		v1.PlatformTags:   v1.Unsupported,
		v1.CollectionRead: v1.RequiresAuth,
	}}, nil
}

func TestUnsupportedAndAuthAreDistinct(t *testing.T) {
	registry := provider.Registry{"vendor": {Capabilities: statusProvider{}}}
	for _, item := range []struct {
		args []string
		code string
	}{
		{[]string{"tags", "list"}, "UNSUPPORTED"},
		{[]string{"collections", "list"}, "AUTH_REQUIRED"},
	} {
		var stdout, stderr bytes.Buffer
		exit := Run(context.Background(), append(item.args, "--json"), &stdout, &stderr, registry)
		if exit != 4 || stdout.Len() != 0 || !strings.Contains(stderr.String(), item.code) {
			t.Fatalf("%d %s %s", exit, &stdout, &stderr)
		}
	}
}

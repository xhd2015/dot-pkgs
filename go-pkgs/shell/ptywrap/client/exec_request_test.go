package client

import (
	"encoding/json"
	"testing"
)

func TestExecRequestOmitsEmptyCredentialFields(t *testing.T) {
	// Requests without credentials must stay byte-compatible with older
	// servers: no null/empty user or tmp_credentials keys.
	b, err := json.Marshal(execRequest{Argv: []string{"id", "-u"}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"argv":["id","-u"]}`
	if string(b) != want {
		t.Fatalf("request = %s want %s", b, want)
	}

	b, err = json.Marshal(execRequest{
		Argv: []string{"/sbin/runuser", "-l", "dev", "-c", "id"},
		User: "dev",
		TmpCredentials: []ExecTmpCredential{
			{Path: "~/.ssh/k", Data: "X-CRED:v1:AAtO", Mode: "0600"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["user"] != "dev" {
		t.Fatalf("user missing: %s", b)
	}
	creds, ok := got["tmp_credentials"].([]any)
	if !ok || len(creds) != 1 {
		t.Fatalf("tmp_credentials missing: %s", b)
	}
	first := creds[0].(map[string]any)
	if first["path"] != "~/.ssh/k" || first["data"] != "X-CRED:v1:AAtO" || first["mode"] != "0600" {
		t.Fatalf("credential fields wrong: %s", b)
	}
}

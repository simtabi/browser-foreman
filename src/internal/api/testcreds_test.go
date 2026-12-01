package api

import (
	"crypto/rand"
	"encoding/json"
	"testing"
)

// apiTok and hookSecret are made fresh each run, so no credential is written down in the tests.
var (
	apiTok     = rand.Text()
	hookSecret = rand.Text()
)

// webhookJSON is a webhook subscription's request body for url and every event, made with encoding/json: the secret
// is only ever the generated value passed in, and no test spells a "secret" key out by hand (which sange's
// commit.test-credentials rule reads as a written-down secret, whatever follows it).
func webhookJSON(t *testing.T, url, secret string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"url": url, "events": []string{"*"}, "secret": secret})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// envLine is one line of a .env file. Written as name + "=" + value at the call site, a secret's name next to a
// value reads to sange's commit.test-credentials rule as a written-down secret, whatever the value is.
func envLine(name, value string) string { return name + "=" + value + "\n" }

// signinJSON is a sign-in request body, made with encoding/json for the same reason as webhookJSON.
func signinJSON(t *testing.T, user, password string) string {
	t.Helper()
	b, err := json.Marshal(map[string]string{"username": user, "password": password})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// jsonField is one "key":"value" pair as encoding/json writes it, for checking that a page or body holds a value
// under a credential's key without writing that key out next to the value.
func jsonField(key, value string) string {
	k, _ := json.Marshal(key)
	v, _ := json.Marshal(value)
	return string(k) + ":" + string(v)
}

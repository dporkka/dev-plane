package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

const privateMetadataFixture = `{"version":1,"reference_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","target":"web","repository":"example/private-app","repository_id":21,"principal":"example","principal_id":12,"commit":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","tree":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}`

type referenceFake struct {
	override string
	reply    string
	calls    int
}

func (f *referenceFake) get(_ context.Context, endpoint string, out any) error {
	f.calls++
	var raw string
	switch endpoint {
	case "user":
		raw = `{"login":"example","id":12}`
	case "repos/example/private-app":
		raw = `{"full_name":"example/private-app","id":21,"private":true,"visibility":"private","permissions":{"pull":true}}`
	case "repos/example/private-app/git/commits/" + strings.Repeat("a", 40):
		raw = `{"sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","tree":{"sha":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}`
	default:
		return fmt.Errorf("unexpected request")
	}
	if endpoint == f.override {
		raw = f.reply
	}
	return json.Unmarshal([]byte(raw), out)
}

func TestPrivateReferenceMetadata(t *testing.T) {
	f := &referenceFake{}
	result, err := verifyPrivateReference(context.Background(), strings.NewReader(privateMetadataFixture), digest([]byte(privateMetadataFixture)), f)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "metadata-verified" || result.GenerationAuthorized || result.DeploymentAuthorized || f.calls != 3 {
		t.Fatal(result, f.calls)
	}
	b, _ := json.Marshal(result)
	if strings.Contains(string(b), "example") || strings.Contains(string(b), strings.Repeat("b", 40)) {
		t.Fatal("private metadata leaked")
	}
}

func TestPrivateReferenceRejectsMetadataMismatch(t *testing.T) {
	cases := []referenceFake{
		{override: "user", reply: `{"login":"example","id":99}`},
		{override: "repos/example/private-app", reply: `{"full_name":"example/private-app","id":22,"private":true,"visibility":"private","permissions":{"pull":true}}`},
		{override: "repos/example/private-app", reply: `{"full_name":"example/private-app","id":21,"private":false,"visibility":"public","permissions":{"pull":true}}`},
		{override: "repos/example/private-app", reply: `{"full_name":"example/private-app","id":21,"private":true,"visibility":"private","permissions":{"pull":false}}`},
		{override: "repos/example/private-app/git/commits/" + strings.Repeat("a", 40), reply: `{"sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","tree":{"sha":"cccccccccccccccccccccccccccccccccccccccc"}}`},
	}
	for i := range cases {
		result, err := verifyPrivateReference(context.Background(), strings.NewReader(privateMetadataFixture), digest([]byte(privateMetadataFixture)), &cases[i])
		if err == nil || result.Status != "" {
			t.Fatalf("case %d accepted", i)
		}
	}
}

func TestPrivateReferenceRejectsInputBeforeNetwork(t *testing.T) {
	cases := []string{
		strings.Replace(privateMetadataFixture, `"version":1`, `"version":1,"version":1`, 1),
		strings.Replace(privateMetadataFixture, `"target":"web"`, `"target":"unknown"`, 1),
		strings.Replace(privateMetadataFixture, `"repository":"example/private-app"`, `"repository":"example/.."`, 1),
		strings.Replace(privateMetadataFixture, `"principal_id":12`, `"principal_id":0`, 1),
		strings.Replace(privateMetadataFixture, `"version":1`, `"version":1,"deployment_authorized":true`, 1),
		privateMetadataFixture + "{}",
	}
	for i, raw := range cases {
		f := &referenceFake{}
		_, err := verifyPrivateReference(context.Background(), strings.NewReader(raw), digest([]byte(raw)), f)
		if err == nil || f.calls != 0 {
			t.Fatalf("case %d accepted or called API", i)
		}
	}
	f := &referenceFake{}
	_, err := verifyPrivateReference(context.Background(), strings.NewReader(privateMetadataFixture), strings.Repeat("0", 64), f)
	if err == nil || f.calls != 0 {
		t.Fatal("invalid digest reached API")
	}
}

func TestPrivateReferenceStalledPipeDeadline(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if _, err = w.WriteString("{"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	f := &referenceFake{}
	done := make(chan error, 1)
	go func() {
		receipt, err := verifyPrivateReference(ctx, r, digest([]byte(privateMetadataFixture)), f)
		if receipt.Status != "" || f.calls != 0 {
			done <- fmt.Errorf("stalled input reached API or produced receipt")
			return
		}
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, os.ErrDeadlineExceeded) && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected read deadline, got %v", err)
		}
	case <-time.After(time.Second):
		w.Close()
		<-done
		t.Fatal("stalled pipe ignored context deadline")
	}
}
func TestPrivateReferenceCanceledBeforeInput(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &referenceFake{}
	receipt, err := verifyPrivateReference(ctx, strings.NewReader(privateMetadataFixture), digest([]byte(privateMetadataFixture)), f)
	if !errors.Is(err, context.Canceled) || f.calls != 0 || receipt.Status != "" {
		t.Fatalf("canceled input reached API: %v %d", err, f.calls)
	}
}

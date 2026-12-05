package events

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
)

// BrokerIdentity is an operator-supplied account, authenticated principal and
// JetStream domain expectation. An empty domain denotes the default domain.
type BrokerIdentity struct {
	Account   string
	Principal string
	Domain    string
}

// NewAccountBound verifies identity before any application stream operations.
// Disable transparent reconnect: a new connection must be freshly verified.
// This is an identity assertion against a trusted broker, not a replacement
// for TLS/server authentication or broker-side authorization.
func NewAccountBound(endpoint string, expected BrokerIdentity) (*Bus, error) {
	if expected.Account == "" || expected.Principal == "" ||
		strings.TrimSpace(expected.Account) != expected.Account ||
		strings.TrimSpace(expected.Principal) != expected.Principal ||
		strings.TrimSpace(expected.Domain) != expected.Domain {
		return nil, errors.New("missing or invalid expected broker identity")
	}
	nc, err := nats.Connect(endpoint, nats.CustomInboxPrefix(principalReplyPrefix(expected.Principal)), nats.NoReconnect(), nats.Timeout(5*time.Second))
	if err != nil {
		return nil, errors.New("connect to expected broker failed")
	}
	verified := false
	defer func() {
		if !verified {
			nc.Close()
		}
	}()
	msg, err := nc.Request("$SYS.REQ.USER.INFO", nil, 5*time.Second)
	if err != nil {
		return nil, errors.New("authenticated broker identity unavailable")
	}
	var info struct {
		Server struct {
			ID string `json:"id"`
		} `json:"server"`
		Data struct {
			Account string `json:"account"`
			User    string `json:"user"`
		} `json:"data"`
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(msg.Data, &info) != nil || (len(info.Error) != 0 && string(info.Error) != "null") ||
		info.Server.ID == "" || info.Server.ID != nc.ConnectedServerId() ||
		info.Data.Account != expected.Account || info.Data.User != expected.Principal {
		return nil, errors.New("authenticated broker account or principal mismatch")
	}
	js, err := nc.JetStream(nats.MaxWait(5 * time.Second))
	if err != nil {
		return nil, errors.New("expected broker JetStream unavailable")
	}
	account, err := js.AccountInfo()
	if err != nil || account == nil || account.Domain != expected.Domain || !nc.IsConnected() {
		return nil, errors.New("expected broker JetStream domain unavailable or mismatched")
	}
	b := &Bus{nc: nc, js: js, streams: make(map[string]nats.StreamConfig), identity: &expected}
	verified = true
	return b, nil
}

// principalReplyPrefix maps an exact authenticated principal expectation to
// one bounded, subject-safe reply namespace. Broker ACLs must independently
// enforce this namespace; a client-selected prefix is not authorization.
func principalReplyPrefix(principal string) string {
	return fmt.Sprintf("_INBOX.dp.%x", sha256.Sum256([]byte(principal)))
}

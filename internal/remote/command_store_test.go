package remote

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
)

type interruptedCore struct {
	recordingCore
	dir string
}

func (c *interruptedCore) Execute(_ context.Context, command contracts.Command) error {
	if err := os.WriteFile(filepath.Join(c.dir, "effect"), []byte(command.Text), 0600); err != nil {
		return err
	}
	os.Exit(86) // No response, no receipt, no deferred cleanup.
	return nil
}

func TestCommandInterruptedAfterEffect(t *testing.T) {
	const env = "GCODE_TEST_COMMAND_CRASH"
	const id = "opaque-submission"
	command := textCommand("side-effect")
	if dir := os.Getenv(env); dir != "" {
		devices, err := OpenDevices(dir)
		if err != nil {
			t.Fatal(err)
		}
		token := testDeviceToken(t, devices, ScopeControl)
		core := &interruptedCore{dir: dir}
		host := startCommandHost(t, Server{Devices: devices, Core: core}, &core.recordingCore, nil, token)
		t.Fatal(host.client.ExecuteWithID(t.Context(), id, command))
	}
	dir := t.TempDir()
	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestCommandInterruptedAfterEffect$")
	child.Env = append(os.Environ(), env+"="+dir)
	output, err := child.CombinedOutput()
	if err == nil || child.ProcessState == nil || child.ProcessState.ExitCode() != 86 {
		t.Fatalf("child did not reach interruption: %v %s", err, output)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "effect")); err != nil || string(data) != command.Text {
		t.Fatalf("missing effect: %v", err)
	}
	devices, err := OpenDevices(dir)
	if err != nil {
		t.Fatal(err)
	}
	core := &recordingCore{}
	host := startCommandHost(t, Server{Devices: devices, Core: core}, core, nil, testDeviceToken(t, devices, ScopeControl))
	if err := host.client.ExecuteWithID(t.Context(), id, command); !errors.Is(err, ErrCommandOutcomeUnknown) {
		t.Fatalf("unconfirmed effect = %v", err)
	}
	if core.count() != 0 {
		t.Fatal("a restarted host repeated the effect")
	}
}

func TestCommandLedgerWriteFailure(t *testing.T) {
	devices, token := testPairedDevices(t, ScopeControl)
	core := &recordingCore{}
	host := startCommandHost(t, Server{Devices: devices, Core: core}, core, nil, token)
	l := devices.ledger
	dir := l.dir
	l.dir = filepath.Join(dir, "absent")
	submission := contracts.CommandSubmission{CommandID: "claim", Command: textCommand("first")}
	if status, _ := host.submit(t, submission); status != http.StatusServiceUnavailable || core.count() != 0 {
		t.Fatalf("admitted without a durable claim: status=%d executions=%d", status, core.count())
	}
	l.dir = dir
	digest, err := commandDigest(submission.Command)
	if err != nil {
		t.Fatal(err)
	}
	if first, _, err := l.begin(t.Context(), submission.CommandID, digest); err != nil || !first {
		t.Fatalf("recover admission: first=%t err=%v", first, err)
	}
	l.dir = filepath.Join(dir, "absent")
	result := l.finish(submission.CommandID, idempotencyOutcome{status: claimAccepted})
	if result.status != claimPending || result.err != unknownOutcomeCode {
		t.Fatalf("acknowledged a failed commit: %+v", result)
	}
	for _, ledger := range []*idempotencyLedger{l, reopenLedger(t, dir)} {
		first, got, err := ledger.begin(t.Context(), submission.CommandID, digest)
		if first || err != nil || got.err != unknownOutcomeCode {
			t.Fatalf("lost claim: first=%t outcome=%+v err=%v", first, got, err)
		}
	}
}

func reopenLedger(t *testing.T, dir string) *idempotencyLedger {
	t.Helper()
	devices, err := OpenDevices(dir)
	if err != nil {
		t.Fatal(err)
	}
	l, err := devices.commandLedger(time.Now)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestCommandLedgerStoresNoPlaintextAndRejectsDamage(t *testing.T) {
	devices := testDevices(t)
	l, err := devices.commandLedger(nil)
	if err != nil {
		t.Fatal(err)
	}
	var digest [32]byte
	outcomes := map[string]idempotencyOutcome{
		"private-command-id": {status: claimRejected, err: "private-error-text"},
		"settings":           {status: claimStaleSettings, err: staleRevisionCode},
		"provider":           {status: claimStaleProvider, err: staleProviderCode},
	}
	for id, outcome := range outcomes {
		if first, _, err := l.begin(t.Context(), id, digest); !first || err != nil {
			t.Fatal(err)
		}
		l.finish(id, outcome)
	}
	reloaded := reopenLedger(t, l.dir)
	for id, expected := range outcomes {
		first, result, err := reloaded.begin(t.Context(), id, digest)
		if err != nil || first || result.status != expected.status || result.err == "" || (expected.status != claimRejected && result.err != expected.err) {
			t.Fatalf("reopened result = %+v, first=%t err=%v", result, first, err)
		}
	}
	path := filepath.Join(l.dir, ledgerName)
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("private-")) {
		t.Fatalf("plaintext or missing receipt file: %v", err)
	}
	data[len(data)/2] ^= 1
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	broken, err := OpenDevices(l.dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (Server{Core: &recordingCore{}, Devices: broken}).Handler(); err == nil {
		t.Fatal("damaged checkpoint silently forgotten")
	}
}

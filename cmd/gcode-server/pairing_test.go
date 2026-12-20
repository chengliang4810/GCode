package main

import (
	"bytes"
	"errors"
	"flag"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gcode/internal/storage"
)

// testPairingCode 是一个形状与宿主真实配对码一致的固定值，只用于断言"它是否泄漏"。
const testPairingCode = "ABCD-EFGH"

func TestPairingCodeFileDeliveryKeepsCodeOutOfOutput(t *testing.T) {
	directory := t.TempDir()
	var console bytes.Buffer
	expiresAt := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	path, err := deliverPairingCode(&console, false, directory, testPairingCode, expiresAt)
	if err != nil {
		t.Fatal(err)
	}
	if want := pairingCodePath(directory); path != want {
		t.Fatalf("code path = %q, want %q", path, want)
	}
	if strings.Contains(console.String(), testPairingCode) {
		t.Fatalf("console output leaked the pairing code: %q", console.String())
	}
	if !strings.Contains(console.String(), path) {
		t.Fatalf("console output does not state where the code went: %q", console.String())
	}
	if !strings.Contains(console.String(), expiresAt.Format(time.RFC3339)) {
		t.Fatalf("console output does not state the deadline: %q", console.String())
	}
}

func TestPairingCodeConsoleDeliveryPrintsCodeAndWritesNoFile(t *testing.T) {
	directory := t.TempDir()
	var console bytes.Buffer
	path, err := deliverPairingCode(&console, true, directory, testPairingCode, time.Now().Add(10*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if path != "" {
		t.Fatalf("console delivery reported a code file: %q", path)
	}
	if !strings.Contains(console.String(), testPairingCode) {
		t.Fatalf("console delivery printed no code: %q", console.String())
	}
	if _, err := os.Stat(pairingCodePath(directory)); !os.IsNotExist(err) {
		t.Fatalf("console delivery wrote a code file: %v", err)
	}
}

func TestOutputIsTerminalRejectsNonConsoleHandles(t *testing.T) {
	if outputIsTerminal(nil) {
		t.Fatal("a missing output is not a terminal")
	}
	sink, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()
	if outputIsTerminal(sink) {
		t.Fatal("the null device is not a terminal")
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	if outputIsTerminal(writer) {
		t.Fatal("a pipe is not a terminal")
	}
}

func TestPairCommandWritesCodeFileWithoutPrintingIt(t *testing.T) {
	directory := t.TempDir()
	stdout, stderr, err := runCLI(t, false, "--data-dir", directory, "--pair")
	if err != nil {
		t.Fatalf("--pair = %v", err)
	}
	path := pairingCodePath(directory)
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("--pair wrote no code file: %v", err)
	}
	code := strings.TrimSpace(string(written))
	if code == "" {
		t.Fatal("--pair wrote an empty code file")
	}
	for _, output := range []struct{ name, text string }{
		{"stdout", stdout},
		{"stderr", stderr},
	} {
		if strings.Contains(output.text, code) {
			t.Fatalf("%s leaked the pairing code", output.name)
		}
	}
	if !strings.Contains(stdout, path) {
		t.Fatal("stdout does not state where the code went")
	}
	// 静态 token 已彻底取消：--pair 不得再生成 server.json。
	if _, err := os.Stat(filepath.Join(directory, "server.json")); !os.IsNotExist(err) {
		t.Fatalf("--pair still writes the removed static token file: %v", err)
	}
	if runtime.GOOS == "windows" {
		t.Log("skipping POSIX permission assertion: Windows does not enforce 0600")
	} else if info, err := os.Stat(path); err != nil {
		t.Fatal(err)
	} else if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("code file mode = %#o, want 0600", perm)
	}
}

func TestPairCommandConsoleKeepsSeedForStartup(t *testing.T) {
	directory := t.TempDir()
	stdout, stderr, err := runCLI(t, true, "--data-dir", directory, "--pair")
	if err != nil {
		t.Fatalf("--pair = %v", err)
	}
	data, err := os.ReadFile(pairingCodePath(directory))
	if err != nil {
		t.Fatal(err)
	}
	code := strings.TrimSpace(string(data))
	if code == "" || !strings.Contains(stdout, "PAIR "+code+"\n") {
		t.Fatal("the console and seed must contain the same pairing code")
	}
	if strings.Contains(stderr, code) {
		t.Fatal("stderr leaked the console pairing code")
	}
}

// 宿主在跑时 --pair 不能抢锁，也不能假装成功：如实报错并指向运行期配对路径。
func TestPairCommandReportsBusyEntryAndPointsAtRuntimePairing(t *testing.T) {
	directory := t.TempDir()
	store, err := storage.Open(storage.Options{Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	_, stderr, err := runCLI(t, false, "--data-dir", directory, "--pair")
	if err == nil {
		t.Fatal("--pair claimed success while a host owns the configuration entry")
	}
	// 宿主占着入口不是缺陷：用 EX_TEMPFAIL 让脚本区分“等一下”与“要修配置”。
	var coded codedError
	if !errors.As(err, &coded) || coded.code != exitBusy {
		t.Fatalf("--pair on a busy entry = %v, want exit code %d", err, exitBusy)
	}
	if !strings.Contains(err.Error(), "POST /v1/pair/code") {
		t.Fatalf("failure offers no runtime pairing path: %v", err)
	}
	if !strings.Contains(stderr, "POST /v1/pair/code") {
		t.Fatalf("stderr does not repeat the runtime pairing path: %q", stderr)
	}
	if _, err := os.Stat(pairingCodePath(directory)); !os.IsNotExist(err) {
		t.Fatalf("busy entry was written to: %v", err)
	}
}

// 静态共享 token 随 RM2 取消：旗标本身必须不存在，否则运维会以为还能拿 token。
func TestShowTokenFlagIsRemoved(t *testing.T) {
	console, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer console.Close()
	previousArgs, previousFlags := os.Args, flag.CommandLine
	previousStdout, previousLog := os.Stdout, log.Writer()
	os.Args = []string{"gcode-server", "--version"}
	flag.CommandLine = flag.NewFlagSet("gcode-server-test", flag.ContinueOnError)
	os.Stdout = console
	defer func() {
		os.Args, flag.CommandLine = previousArgs, previousFlags
		os.Stdout = previousStdout
		log.SetOutput(previousLog)
	}()
	if err := run(); err != nil {
		t.Fatalf("--version = %v", err)
	}
	if flag.CommandLine.Lookup("show-token") != nil {
		t.Fatal("--show-token still exists after the static token model was removed")
	}
	if flag.CommandLine.Lookup("pair") == nil {
		t.Fatal("--pair is not registered")
	}
}

// 首启（无设备、非 TTY）时宿主只把码写进 0600 种子文件，控制台与日志都只出现路径；
// 同一份种子再次启动不会被换掉，否则运维手上的码会失效。
func TestStartupBootstrapDeliversPairingCodeWithoutLeakingIt(t *testing.T) {
	directory := t.TempDir()
	var console, logged bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logged)
	defer log.SetOutput(previous)
	devices, open, err := bootstrapPairingCode(directory, &console, false)
	if err != nil {
		t.Fatal(err)
	}
	if !open {
		t.Fatal("an empty device table must report that pairing is open")
	}
	path := pairingCodePath(directory)
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("bootstrap wrote no code file: %v", err)
	}
	code := strings.TrimSpace(string(written))
	if code == "" {
		t.Fatal("bootstrap wrote an empty code file")
	}
	if strings.Contains(console.String(), code) {
		t.Fatalf("bootstrap leaked the code to the console: %q", console.String())
	}
	if strings.Contains(logged.String(), code) {
		t.Fatalf("bootstrap leaked the code into the log: %q", logged.String())
	}
	if !strings.Contains(logged.String(), path) {
		t.Fatalf("log does not state where the code went: %q", logged.String())
	}
	// 设备表接管了这份种子：同一个码在内存里也是活的，配对后由宿主删文件。
	live, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatalf("bootstrap code is not live in the device table: %v", err)
	}
	if live != code {
		t.Fatalf("device table holds %q but the file holds %q", live, code)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(path); err != nil {
			t.Fatal(err)
		} else if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("code file mode = %#o, want 0600", perm)
		}
	}
	// 第二次启动复用同一份种子，不重新发码。
	logged.Reset()
	console.Reset()
	_, openAgain, err := bootstrapPairingCode(directory, &console, false)
	if err != nil {
		t.Fatal(err)
	}
	if !openAgain {
		t.Fatal("second start no longer reports open pairing")
	}
	again, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(again)) != code {
		t.Fatalf("second start replaced the operator's code: %q", strings.TrimSpace(string(again)))
	}
}

// runCLI runs the command with swapped process globals and returns everything it
// printed. Callers always pass a fresh temporary --data-dir: it never touches an
// existing profile or service.
func runCLI(t *testing.T, terminal bool, arguments ...string) (stdout, stderr string, result error) {
	t.Helper()
	stdoutFile, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer stdoutFile.Close()
	stderrFile, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer stderrFile.Close()
	previousArgs, previousFlags := os.Args, flag.CommandLine
	previousStdout, previousStderr, previousLog := os.Stdout, os.Stderr, log.Writer()
	previousTerminal := outputIsTerminal
	os.Args = append([]string{"gcode-server"}, arguments...)
	flag.CommandLine = flag.NewFlagSet("gcode-server-test", flag.ContinueOnError)
	os.Stdout, os.Stderr = stdoutFile, stderrFile
	log.SetOutput(stderrFile)
	if terminal {
		// A regular file captures console output. Redirected output uses real detection.
		outputIsTerminal = func(*os.File) bool { return true }
	}
	defer func() {
		os.Args, flag.CommandLine = previousArgs, previousFlags
		os.Stdout, os.Stderr = previousStdout, previousStderr
		log.SetOutput(previousLog)
		outputIsTerminal = previousTerminal
	}()
	result = run()
	_ = stdoutFile.Sync()
	_ = stderrFile.Sync()
	read, readErr := os.ReadFile(stdoutFile.Name())
	if readErr != nil {
		t.Fatal(readErr)
	}
	logged, logErr := os.ReadFile(stderrFile.Name())
	if logErr != nil {
		t.Fatal(logErr)
	}
	return string(read), string(logged), result
}

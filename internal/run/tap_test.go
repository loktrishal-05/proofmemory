package run

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestReadTAPIgnoresFailureCodeInsideErrorMessage(t *testing.T) {
	output := strings.Join([]string{
		"not ok 1 - crashes",
		"  ---",
		"  error: |-",
		"    code: 'ERR_ASSERTION'",
		"  code: 'ERR_TEST_FAILURE'",
		"  ...",
		"# tests 1",
		"# fail 1",
		"# cancelled 0",
		"# skipped 0",
		"# todo 0",
		"",
	}, "\n")
	if got := ReadTAP(output); got.Outcome != "error" {
		t.Fatalf("ReadTAP outcome = %q, want error", got.Outcome)
	}
}

func TestProofNetwork(t *testing.T) {
	if got := TestNetworkState("v25.0.0"); got != "blocked" {
		t.Fatalf("Node 25 network = %s", got)
	}
	version, err := NodeVersion()
	if err != nil || TestNetworkState(version) == "open" {
		t.Log("Installed Node has no available network isolation")
		return
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const file = "network.test.cjs"
	err = os.WriteFile(filepath.Join(dir, file), []byte(`
  const test = require('node:test');
  const net = require('node:net');
  test('cannot connect', { timeout: 3000 }, async () => {
   await new Promise((resolve, reject) => {
    try {
     const socket = net.connect(Number(process.env.FLAKE_SEED), '127.0.0.1');
     socket.once('error', resolve);
     socket.once('connect', () => {
      socket.destroy();
      reject(new Error('network is open'));
     });
    } catch (err) {
     if (err.code !== 'ERR_ACCESS_DENIED') reject(err);
     else resolve();
    }
   });
  });
 `), 0600)
	if err != nil {
		t.Fatal(err)
	}
	if result := RunTestsSeed(dir, []string{file}, port); result.Outcome != "pass" {
		t.Fatalf("network proof: %+v", result)
	}
}

func TestFailureDetailRedactsBeforeTruncation(t *testing.T) {
	const secret = "questionable-example-password-that-crosses-the-limit"
	t.Setenv("FIXTURE_PASSWORD", secret)
	output := "not ok 1 - proof\n  ---\n  error: " + strings.Repeat("x", 280) + " " + secret +
		"\n  ...\n# tests 1\n# fail 1\n# cancelled 0\n# skipped 0\n# todo 0\n"
	if detail := ReadTAP(output).Detail; strings.Contains(detail, secret[:19]) || !strings.Contains(detail, "REDACTED") {
		t.Fatalf("unexpected detail: %q", detail)
	}
}

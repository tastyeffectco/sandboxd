package egress

import (
	"sync"
	"testing"
)

// The Prometheus "reason" label for each nftables drop-rule comment.
func TestReasonFromComment(t *testing.T) {
	for comment, want := range map[string]string{
		"block cloud metadata":               "metadata",
		"block outbound SMTP":                "smtp",
		"block abuse list":                   "abuse",
		"block sandbox SSH except git hosts": "ssh",
		"block sandbox cross-host":           "cross_sandbox",
		"block RFC1918 10/8":                 "rfc1918",
		"block RFC1918 172.16/12":            "rfc1918",
		"block RFC1918 192.168/16":           "rfc1918",
		"allow established":                  "",
		"":                                   "",
	} {
		if got := reasonFromComment(comment); got != want {
			t.Errorf("reasonFromComment(%q) = %q, want %q", comment, got, want)
		}
	}
}

func TestPortBucketKeepsFourValues(t *testing.T) {
	for port, want := range map[int]string{80: "http", 443: "https", 22: "ssh", 8080: "other", 25: "other", 0: "other"} {
		if got := portBucket(port); got != want {
			t.Errorf("portBucket(%d) = %q, want %q", port, got, want)
		}
	}
}

func TestKernelLogFieldsAreParsed(t *testing.T) {
	line := "sandbox-egress IN=docker0 OUT=ens3 MAC=02:42 SRC=172.17.0.5 DST=93.184.216.34 LEN=60 PROTO=TCP SPT=40000 DPT=443 SYN"
	if got := matchOne(srcRE, line); got != "172.17.0.5" {
		t.Errorf("SRC = %q", got)
	}
	if got := matchOne(dstRE, line); got != "93.184.216.34" {
		t.Errorf("DST = %q", got)
	}
	if got := matchOne(dptRE, line); got != "443" {
		t.Errorf("DPT = %q (SPT must not match)", got)
	}
	if got := matchOne(dptRE, "sandbox-egress SRC=1.2.3.4"); got != "" {
		t.Errorf("missing field = %q, want empty", got)
	}
}

func TestIsV4(t *testing.T) {
	for s, want := range map[string]bool{"172.17.0.5": true, "::1": false, "2001:db8::1": false, "not-an-ip": false, "": false} {
		if got := isV4(s); got != want {
			t.Errorf("isV4(%q) = %v", s, got)
		}
	}
}

func TestNftErrorsThatMeanNothingToDo(t *testing.T) {
	if !isAlreadyExists([]byte("Error: Could not process rule: File exists")) || !isAlreadyExists([]byte("element ALREADY IN USE")) {
		t.Error("an element that already exists should be ignored")
	}
	if !isNotFound([]byte("Error: No such file or directory")) {
		t.Error("deleting an element that is gone should be ignored")
	}
	if isAlreadyExists([]byte("Error: syntax error")) || isNotFound([]byte("Error: syntax error")) {
		t.Error("a real error was treated as harmless")
	}
}

func TestSourceMap(t *testing.T) {
	m := NewSourceMap()
	m.Set("172.17.0.5", "sb1")
	m.Set("", "ignored")
	m.Set("172.17.0.6", "")
	if m.Lookup("172.17.0.5") != "sb1" || m.Len() != 1 {
		t.Fatalf("lookup %q len %d", m.Lookup("172.17.0.5"), m.Len())
	}
	m.Set("172.17.0.5", "sb2") // docker can hand an ip to another sandbox after a restart
	if m.Lookup("172.17.0.5") != "sb2" {
		t.Fatal("overwrite did not take")
	}
	m.Forget("172.17.0.5")
	m.Forget("never-set")
	m.Forget("")
	if m.Lookup("172.17.0.5") != "" || m.Len() != 0 {
		t.Fatal("Forget did not remove the entry")
	}
}

func TestSourceMapIsSafeForConcurrentUse(t *testing.T) {
	m := NewSourceMap()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); m.Set("10.0.0.1", "sb"); m.Forget("10.0.0.1") }()
		go func() { defer wg.Done(); _ = m.Lookup("10.0.0.1"); _ = m.Len() }()
	}
	wg.Wait()
}

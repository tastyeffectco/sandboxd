package reaper

import "testing"

func TestAvailablePct(t *testing.T) {
	if got := (MemInfo{Total: 1000, Available: 250}).AvailablePct(); got != 25 {
		t.Errorf("25%% expected, got %v", got)
	}
	// No total (unreadable /proc/meminfo) never looks like memory pressure.
	if got := (MemInfo{}).AvailablePct(); got != 100 {
		t.Errorf("zero total: want 100, got %v", got)
	}
}

func TestAvailableBytesConvertsFromKB(t *testing.T) {
	if got := (MemInfo{Available: 2}).AvailableBytes(); got != 2048 {
		t.Errorf("got %d", got)
	}
}

func TestReadMemInfoReadsThisHost(t *testing.T) {
	mi, err := ReadMemInfo()
	if err != nil {
		t.Fatalf("ReadMemInfo: %v", err)
	}
	if mi.Total == 0 || mi.Available == 0 || mi.Available > mi.Total {
		t.Fatalf("implausible meminfo %+v", mi)
	}
}

func TestReadCgroupMemoryCurrentForAGoneSandbox(t *testing.T) {
	// No cgroup path recorded, or a cgroup already torn down: 0 means "not a
	// candidate" to the pressure reaper, not an error.
	for _, rel := range []string{"", "/sandboxd-test-no-such-cgroup"} {
		n, err := ReadCgroupMemoryCurrent(rel)
		if err != nil || n != 0 {
			t.Errorf("ReadCgroupMemoryCurrent(%q) = %d, %v; want 0, nil", rel, n, err)
		}
	}
}

package metrics

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// sample returns the observation count (histograms) or value (counters) of
// metric name with label op=<op>, read back from the package's Registry.
func sample(t *testing.T, name, op string) float64 {
	t.Helper()
	families, err := Registry.Gather()
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}
	for _, f := range families {
		if f.GetName() != name {
			continue
		}
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "op" && l.GetValue() == op {
					if h := m.GetHistogram(); h != nil {
						return float64(h.GetSampleCount())
					}
					return m.GetCounter().GetValue()
				}
			}
		}
	}
	return 0
}

func TestObserveDockerCountsErrorsOnlyWhenTheCallFailed(t *testing.T) {
	const op = "metrics-test-op"
	var ok error
	ObserveDocker(op, time.Now(), &ok)
	failed := errors.New("boom")
	ObserveDocker(op, time.Now(), &failed)
	ObserveDocker(op, time.Now(), nil)

	if got := sample(t, "sandboxd_docker_command_duration_seconds", op); got != 3 {
		t.Errorf("duration observations = %v, want 3 (every call is timed)", got)
	}
	if got := sample(t, "sandboxd_docker_command_errors_total", op); got != 1 {
		t.Errorf("errors = %v, want 1 (only the failed call)", got)
	}
}

func TestEveryMetricIsNamedSandboxd(t *testing.T) {
	families, err := Registry.Gather()
	if err != nil {
		t.Fatalf("Gather: %v", err)
	}
	for _, f := range families {
		if !strings.HasPrefix(f.GetName(), "sandboxd_") {
			t.Errorf("%s: every metric should start with sandboxd_", f.GetName())
		}
		if strings.TrimSpace(f.GetHelp()) == "" {
			t.Errorf("%s has no help text", f.GetName())
		}
	}
}

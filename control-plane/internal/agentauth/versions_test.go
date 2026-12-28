package agentauth

import (
	"os"
	"strings"
	"testing"
)

func TestCodexVersionMatchesImage(t *testing.T) {
	raw, err := os.ReadFile("../../../image/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "@openai/codex@"+CodexCLIVersion+" ") {
		t.Fatalf("image/Dockerfile must install @openai/codex@%s (agentauth.CodexCLIVersion)", CodexCLIVersion)
	}
}

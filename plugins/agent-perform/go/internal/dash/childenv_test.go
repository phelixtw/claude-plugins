package dash

import (
	"slices"
	"testing"
)

func TestChildEnvTrimsTheTokenAndDropsTheAPIKey(t *testing.T) {
	got := childEnv([]string{"HOME=/h", "ANTHROPIC_API_KEY=k", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-x\n"})
	want := []string{"HOME=/h", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-x"}
	if !slices.Equal(got, want) {
		t.Errorf("childEnv = %q, want %q", got, want)
	}
}

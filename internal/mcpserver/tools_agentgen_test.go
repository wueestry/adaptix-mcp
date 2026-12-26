package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
	"github.com/wueestry/adaptix-mcp/internal/config"
)

func TestGenerateAgentWritesFile(t *testing.T) {
	content := []byte{0x7f, 'E', 'L', 'F', 0x00, 0x02, 0x03, 0xff, 'S', 'E', 'C', 'R', 'E', 'T'}
	fake := &fakeAPI{generateResult: &adaptix.GeneratedAgent{Filename: "beacon_linux.bin", Content: content}}
	base := t.TempDir()
	outDir := filepath.Join(base, "out")
	tl := testTools(fake, config.Config{OutputDir: outDir})

	res, out, err := tl.generateAgent(context.Background(), nil, generateAgentInput{
		AgentName:     " beacon ",
		ListenerNames: []string{" http1 ", "tcp1"},
		Config:        `{"some":"config"}`,
	})
	if err != nil {
		t.Fatalf("generateAgent() error = %v", err)
	}

	if len(fake.generateCalls) != 1 {
		t.Fatalf("generate API calls = %d, want 1", len(fake.generateCalls))
	}
	call := fake.generateCalls[0]
	if call.agentName != "beacon" || strings.Join(call.listenerNames, ",") != "http1,tcp1" || call.config != `{"some":"config"}` {
		t.Errorf("GenerateAgent call = %+v", call)
	}

	sum := sha256.Sum256(content)
	wantHash := hex.EncodeToString(sum[:])
	wantPath := filepath.Join(outDir, "beacon_linux.bin")
	if out.Filename != "beacon_linux.bin" || out.Size != len(content) || out.SHA256 != wantHash || out.Path != wantPath {
		t.Errorf("output = %+v, want path=%q size=%d sha256=%s", out, wantPath, len(content), wantHash)
	}

	gotBytes, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("read generated file: %v", err)
	}
	if string(gotBytes) != string(content) {
		t.Errorf("file bytes = %v, want %v", gotBytes, content)
	}

	fileInfo, err := os.Stat(wantPath)
	if err != nil {
		t.Fatalf("stat generated file: %v", err)
	}
	if perm := fileInfo.Mode().Perm(); perm != 0o600 {
		t.Errorf("file mode = %o, want 600", perm)
	}
	dirInfo, err := os.Stat(outDir)
	if err != nil {
		t.Fatalf("stat output dir: %v", err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Errorf("output dir mode = %o, want 700", perm)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatalf("read output dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "beacon_linux.bin" {
		t.Errorf("output dir entries = %v, want only beacon_linux.bin (no leftover temp files)", entries)
	}

	text := resultText(t, res)
	for _, want := range []string{wantPath, wantHash, `"filename":"beacon_linux.bin"`} {
		if !strings.Contains(text, want) {
			t.Errorf("result text %q missing %q", text, want)
		}
	}
	b64 := base64.StdEncoding.EncodeToString(content)
	for _, leak := range []string{b64, string(content), "SECRET"} {
		if strings.Contains(text, leak) {
			t.Errorf("result text leaks binary payload %q: %s", leak, text)
		}
	}

	// Generating again replaces the existing file atomically with 0600 perms
	// even when the old file had looser permissions.
	if err := os.Chmod(wantPath, 0o644); err != nil {
		t.Fatal(err)
	}
	newContent := []byte("NEW-BINARY-CONTENT")
	fake.generateResult = &adaptix.GeneratedAgent{Filename: "beacon_linux.bin", Content: newContent}
	_, out2, err := tl.generateAgent(context.Background(), nil, generateAgentInput{
		AgentName:     "beacon",
		ListenerNames: []string{"http1"},
	})
	if err != nil {
		t.Fatalf("second generateAgent() error = %v", err)
	}
	newSum := sha256.Sum256(newContent)
	if out2.SHA256 != hex.EncodeToString(newSum[:]) || out2.Size != len(newContent) {
		t.Errorf("second output = %+v", out2)
	}
	gotBytes, err = os.ReadFile(wantPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBytes) != string(newContent) {
		t.Errorf("file bytes after overwrite = %q, want %q", gotBytes, newContent)
	}
	fileInfo, err = os.Stat(wantPath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fileInfo.Mode().Perm(); perm != 0o600 {
		t.Errorf("file mode after overwrite = %o, want 600", perm)
	}
}

func TestGenerateAgentRejectsUnsafeFilenames(t *testing.T) {
	names := []string{
		"",
		"   ",
		".",
		"..",
		"../../evil",
		"/etc/passwd",
		`..\evil`,
		`sub\dir\agent.bin`,
		"sub/dir/agent.bin",
		"bad\x00name",
		"bad\nname",
		" agent.bin",
		"agent.bin ",
		" agent.bin ",
		"CON",
		"con.txt",
		"NUL",
		"nul.bin",
		"PRN",
		"AUX",
		"COM1",
		"com9.log",
		"LPT1",
		"lpt9.bin",
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			outDir := filepath.Join(base, "out")
			fake := &fakeAPI{generateResult: &adaptix.GeneratedAgent{Filename: name, Content: []byte("binary")}}
			tl := testTools(fake, config.Config{OutputDir: outDir})

			res, out, err := tl.generateAgent(context.Background(), nil, generateAgentInput{
				AgentName:     "beacon",
				ListenerNames: []string{"http1"},
			})
			if err == nil || !strings.Contains(err.Error(), "unsafe generated agent filename") {
				t.Fatalf("generateAgent(%q) error = %v, want unsafe filename error", name, err)
			}
			if res != nil || out != (generateAgentOutput{}) {
				t.Errorf("unsafe filename returned result: res=%v out=%+v", res, out)
			}
			if _, statErr := os.Stat(outDir); !os.IsNotExist(statErr) {
				t.Errorf("output dir was created for unsafe filename %q (stat err=%v)", name, statErr)
			}
			if _, statErr := os.Stat(filepath.Join(base, "evil")); !os.IsNotExist(statErr) {
				t.Errorf("file escaped output dir for filename %q", name)
			}
		})
	}
}

func TestGenerateAgentErrors(t *testing.T) {
	t.Run("empty or missing agent content", func(t *testing.T) {
		for _, result := range []*adaptix.GeneratedAgent{
			nil,
			{Filename: "agent.bin", Content: nil},
			{Filename: "agent.bin", Content: []byte{}},
		} {
			outDir := filepath.Join(t.TempDir(), "out")
			fake := &fakeAPI{generateResult: result}
			tl := testTools(fake, config.Config{OutputDir: outDir})
			_, _, err := tl.generateAgent(context.Background(), nil, generateAgentInput{
				AgentName:     "beacon",
				ListenerNames: []string{"http1"},
			})
			if err == nil || !strings.Contains(err.Error(), "empty agent binary") {
				t.Errorf("generateAgent(%+v) error = %v, want empty agent binary error", result, err)
			}
			if _, statErr := os.Stat(outDir); !os.IsNotExist(statErr) {
				t.Errorf("output dir created despite empty binary")
			}
		}
	})

	t.Run("API error propagates", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "out")
		fake := &fakeAPI{generateErr: &adaptix.APIError{Message: "agent builder not found"}}
		tl := testTools(fake, config.Config{OutputDir: outDir})
		_, _, err := tl.generateAgent(context.Background(), nil, generateAgentInput{
			AgentName:     "beacon",
			ListenerNames: []string{"http1"},
		})
		if !errors.Is(err, adaptix.ErrAPI) || !strings.Contains(err.Error(), "agent builder not found") {
			t.Fatalf("error = %v, want ErrAPI with server message", err)
		}
		if _, statErr := os.Stat(outDir); !os.IsNotExist(statErr) {
			t.Errorf("output dir created on API error")
		}
	})

	t.Run("input validation before API call", func(t *testing.T) {
		bad := []generateAgentInput{
			{AgentName: "  ", ListenerNames: []string{"http1"}},
			{AgentName: "beacon"},
			{AgentName: "beacon", ListenerNames: []string{}},
			{AgentName: "beacon", ListenerNames: []string{"http1", "  "}},
		}
		for _, in := range bad {
			fake := &fakeAPI{}
			tl := testTools(fake, config.Config{OutputDir: filepath.Join(t.TempDir(), "out")})
			if _, _, err := tl.generateAgent(context.Background(), nil, in); err == nil {
				t.Errorf("generateAgent(%+v) error = nil, want validation error", in)
			}
			if len(fake.generateCalls) != 0 {
				t.Errorf("GenerateAgent API called for invalid input %+v", in)
			}
		}
	})
}

func TestNewToolsDefaultOutputDir(t *testing.T) {
	tl := newTools(&fakeAPI{}, config.Config{})
	if tl.outputDir != config.DefaultOutputDir {
		t.Errorf("default outputDir = %q, want %q", tl.outputDir, config.DefaultOutputDir)
	}
}

package mcpserver

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/adaptix"
	"github.com/wueestry/adaptix-mcp/internal/config"
)

func lastMutationArg(t *testing.T, fake *fakeAPI, method string) any {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	for i := len(fake.mutationCalls) - 1; i >= 0; i-- {
		if fake.mutationCalls[i].method == method {
			return fake.mutationCalls[i].arg
		}
	}
	t.Fatalf("no mutation call recorded for %s", method)
	return nil
}

func TestListenerMutationTools(t *testing.T) {
	ctx := context.Background()
	fake := &fakeAPI{}
	tl := testTools(fake, config.Config{})

	res, out, err := tl.listenerCreate(ctx, nil, listenerConfigInput{Name: " http1 ", Type: " http ", Config: `{"bind":"0.0.0.0:443"}`})
	if err != nil {
		t.Fatalf("listenerCreate() error = %v", err)
	}
	wantCreate := adaptix.ListenerConfig{ListenerName: "http1", ConfigType: "http", Config: `{"bind":"0.0.0.0:443"}`}
	if got := lastMutationArg(t, fake, "CreateListener"); !reflect.DeepEqual(got, wantCreate) {
		t.Errorf("CreateListener arg = %#v, want %#v", got, wantCreate)
	}
	if out != (listenerMutationOutput{Action: "created", Name: "http1", Type: "http"}) {
		t.Errorf("create output = %+v", out)
	}
	if text := resultText(t, res); !strings.Contains(text, `"action":"created"`) {
		t.Errorf("create text = %q", text)
	}

	_, out, err = tl.listenerEdit(ctx, nil, listenerConfigInput{Name: "http1", Type: "http", Config: "{}"})
	if err != nil {
		t.Fatalf("listenerEdit() error = %v", err)
	}
	wantEdit := adaptix.ListenerConfig{ListenerName: "http1", ConfigType: "http", Config: "{}"}
	if got := lastMutationArg(t, fake, "EditListener"); !reflect.DeepEqual(got, wantEdit) {
		t.Errorf("EditListener arg = %#v, want %#v", got, wantEdit)
	}
	if out.Action != "edited" {
		t.Errorf("edit output = %+v", out)
	}

	for _, tc := range []struct {
		name   string
		action string
		call   func(context.Context, *mcp.CallToolRequest, listenerControlInput) (*mcp.CallToolResult, listenerMutationOutput, error)
		method string
	}{
		{"stop", "stopped", tl.listenerStop, "StopListener"},
		{"pause", "paused", tl.listenerPause, "PauseListener"},
		{"resume", "resumed", tl.listenerResume, "ResumeListener"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, out, err := tc.call(ctx, nil, listenerControlInput{Name: " http1 ", Type: " http "})
			if err != nil {
				t.Fatalf("listener %s error = %v", tc.name, err)
			}
			want := adaptix.ListenerControlRequest{Name: "http1", Type: "http"}
			if got := lastMutationArg(t, fake, tc.method); !reflect.DeepEqual(got, want) {
				t.Errorf("%s arg = %#v, want %#v", tc.method, got, want)
			}
			if out != (listenerMutationOutput{Action: tc.action, Name: "http1", Type: "http"}) {
				t.Errorf("%s output = %+v", tc.name, out)
			}
		})
	}

	t.Run("validation", func(t *testing.T) {
		bad := []listenerConfigInput{
			{Name: " ", Type: "http", Config: "{}"},
			{Name: "l", Type: " ", Config: "{}"},
			{Name: "l", Type: "http", Config: "  "},
		}
		for _, in := range bad {
			if _, _, err := tl.listenerCreate(ctx, nil, in); err == nil {
				t.Errorf("listenerCreate(%+v) error = nil, want validation error", in)
			}
			if _, _, err := tl.listenerEdit(ctx, nil, in); err == nil {
				t.Errorf("listenerEdit(%+v) error = nil, want validation error", in)
			}
		}
		for _, in := range []listenerControlInput{{Name: "", Type: "http"}, {Name: "l", Type: " "}} {
			if _, _, err := tl.listenerStop(ctx, nil, in); err == nil {
				t.Errorf("listenerStop(%+v) error = nil, want validation error", in)
			}
		}
	})

	t.Run("API error propagates", func(t *testing.T) {
		fakeErr := &fakeAPI{mutationErrs: map[string]error{"EditListener": &adaptix.APIError{Message: "listener not found"}}}
		tlErr := testTools(fakeErr, config.Config{})
		_, _, err := tlErr.listenerEdit(ctx, nil, listenerConfigInput{Name: "l", Type: "http", Config: "{}"})
		if !errors.Is(err, adaptix.ErrAPI) || !strings.Contains(err.Error(), "listener not found") {
			t.Fatalf("error = %v, want ErrAPI with server message", err)
		}
	})
}

func TestCredsMutationTools(t *testing.T) {
	ctx := context.Background()
	fake := &fakeAPI{}
	tl := testTools(fake, config.Config{})

	entries := []credentialAddEntryInput{
		{Username: "alice", Password: "super-secret-pw", Realm: "CORP", Type: "plain", Tag: "t1", Storage: "manual", Host: "10.0.0.1", AgentID: "agent-1"},
		{Username: "bob", Password: "other-secret"},
	}
	res, addOut, err := tl.credsAdd(ctx, nil, credsAddInput{Creds: entries})
	if err != nil {
		t.Fatalf("credsAdd() error = %v", err)
	}
	wantAdd := adaptix.CredentialsAddRequest{Creds: []adaptix.CredentialAddEntry{
		{Username: "alice", Password: "super-secret-pw", Realm: "CORP", Type: "plain", Tag: "t1", Storage: "manual", Host: "10.0.0.1", AgentID: "agent-1"},
		{Username: "bob", Password: "other-secret"},
	}}
	if got := lastMutationArg(t, fake, "AddCredentials"); !reflect.DeepEqual(got, wantAdd) {
		t.Errorf("AddCredentials arg = %#v, want %#v", got, wantAdd)
	}
	if addOut != (credsAddOutput{Action: "added", Count: 2}) {
		t.Errorf("add output = %+v", addOut)
	}
	text := resultText(t, res)
	for _, secret := range []string{"super-secret-pw", "other-secret", "alice", "bob"} {
		if strings.Contains(text, secret) {
			t.Errorf("credsAdd result %q leaks %q", text, secret)
		}
	}

	res, editOut, err := tl.credsEdit(ctx, nil, credsEditInput{
		CredID: " c1 ", Username: "alice", Password: "new-secret", Realm: "CORP",
		Type: "plain", Tag: "t2", Storage: "manual", Host: "10.0.0.2",
	})
	if err != nil {
		t.Fatalf("credsEdit() error = %v", err)
	}
	wantEdit := adaptix.CredentialEditRequest{
		CredID: "c1", Username: "alice", Password: "new-secret", Realm: "CORP",
		Type: "plain", Tag: "t2", Storage: "manual", Host: "10.0.0.2",
	}
	if got := lastMutationArg(t, fake, "EditCredential"); !reflect.DeepEqual(got, wantEdit) {
		t.Errorf("EditCredential arg = %#v, want %#v", got, wantEdit)
	}
	if editOut != (credsEditOutput{Action: "edited", CredID: "c1"}) {
		t.Errorf("edit output = %+v", editOut)
	}
	text = resultText(t, res)
	if strings.Contains(text, "new-secret") {
		t.Errorf("credsEdit result %q leaks password", text)
	}

	_, removeOut, err := tl.credsRemove(ctx, nil, credsRemoveInput{CredIDArray: []string{" c1 ", "c2"}})
	if err != nil {
		t.Fatalf("credsRemove() error = %v", err)
	}
	wantRemove := adaptix.CredentialsRemoveRequest{CredIDs: []string{"c1", "c2"}}
	if got := lastMutationArg(t, fake, "RemoveCredentials"); !reflect.DeepEqual(got, wantRemove) {
		t.Errorf("RemoveCredentials arg = %#v, want %#v", got, wantRemove)
	}
	if removeOut.Action != "removed" || strings.Join(removeOut.CredIDArray, ",") != "c1,c2" {
		t.Errorf("remove output = %+v", removeOut)
	}

	_, tagOut, err := tl.credsSetTag(ctx, nil, credsSetTagInput{IDArray: []string{"c1", " c2 "}, Tag: " tag1 "})
	if err != nil {
		t.Fatalf("credsSetTag() error = %v", err)
	}
	wantTag := adaptix.CredentialsSetTagRequest{IDs: []string{"c1", "c2"}, Tag: "tag1"}
	if got := lastMutationArg(t, fake, "SetCredentialTags"); !reflect.DeepEqual(got, wantTag) {
		t.Errorf("SetCredentialTags arg = %#v, want %#v", got, wantTag)
	}
	if tagOut.Action != "tag_set" || tagOut.Tag != "tag1" || strings.Join(tagOut.IDArray, ",") != "c1,c2" {
		t.Errorf("set tag output = %+v", tagOut)
	}

	t.Run("validation", func(t *testing.T) {
		if _, _, err := tl.credsAdd(ctx, nil, credsAddInput{}); err == nil {
			t.Error("credsAdd empty list error = nil, want error")
		}
		if _, _, err := tl.credsEdit(ctx, nil, credsEditInput{CredID: " "}); err == nil {
			t.Error("credsEdit blank id error = nil, want error")
		}
		for _, ids := range [][]string{nil, {}, {"c1", " "}} {
			if _, _, err := tl.credsRemove(ctx, nil, credsRemoveInput{CredIDArray: ids}); err == nil {
				t.Errorf("credsRemove(%v) error = nil, want error", ids)
			}
			if _, _, err := tl.credsSetTag(ctx, nil, credsSetTagInput{IDArray: ids}); err == nil {
				t.Errorf("credsSetTag(%v) error = nil, want error", ids)
			}
		}
	})

	t.Run("API error propagates without secrets", func(t *testing.T) {
		fakeErr := &fakeAPI{mutationErrs: map[string]error{"AddCredentials": &adaptix.APIError{Message: "add failed"}}}
		tlErr := testTools(fakeErr, config.Config{})
		_, _, err := tlErr.credsAdd(ctx, nil, credsAddInput{Creds: entries})
		if !errors.Is(err, adaptix.ErrAPI) || !strings.Contains(err.Error(), "add failed") {
			t.Fatalf("error = %v, want ErrAPI", err)
		}
		if strings.Contains(err.Error(), "super-secret-pw") {
			t.Errorf("error %q leaks password", err)
		}
	})
}

func TestTargetMutationTools(t *testing.T) {
	ctx := context.Background()
	fake := &fakeAPI{}
	tl := testTools(fake, config.Config{})

	res, addOut, err := tl.targetAdd(ctx, nil, targetAddInput{Targets: []targetAddEntryInput{{
		Computer: "host1", Domain: "corp", Address: "10.0.0.5", OS: 1,
		OSDesk: "Windows", Tag: "t1", Info: "info1", Alive: true,
	}}})
	if err != nil {
		t.Fatalf("targetAdd() error = %v", err)
	}
	wantAdd := adaptix.TargetsAddRequest{Targets: []adaptix.TargetAddEntry{{
		Computer: "host1", Domain: "corp", Address: "10.0.0.5", OS: 1,
		OSDesk: "Windows", Tag: "t1", Info: "info1", Alive: true,
	}}}
	if got := lastMutationArg(t, fake, "AddTargets"); !reflect.DeepEqual(got, wantAdd) {
		t.Errorf("AddTargets arg = %#v, want %#v", got, wantAdd)
	}
	if addOut != (targetAddOutput{Action: "added", Count: 1}) {
		t.Errorf("add output = %+v", addOut)
	}
	if text := resultText(t, res); !strings.Contains(text, `"action":"added"`) {
		t.Errorf("add text = %q", text)
	}

	_, editOut, err := tl.targetEdit(ctx, nil, targetEditInput{
		TargetID: " t1 ", Computer: "host1", Domain: "corp", Address: "10.0.0.5", OS: 2,
		OSDesk: "Linux", Tag: "t2", Info: "info2", Alive: false,
	})
	if err != nil {
		t.Fatalf("targetEdit() error = %v", err)
	}
	wantEdit := adaptix.TargetEditRequest{
		TargetID: "t1", Computer: "host1", Domain: "corp", Address: "10.0.0.5", OS: 2,
		OSDesk: "Linux", Tag: "t2", Info: "info2", Alive: false,
	}
	if got := lastMutationArg(t, fake, "EditTarget"); !reflect.DeepEqual(got, wantEdit) {
		t.Errorf("EditTarget arg = %#v, want %#v", got, wantEdit)
	}
	if editOut != (targetEditOutput{Action: "edited", TargetID: "t1"}) {
		t.Errorf("edit output = %+v", editOut)
	}

	_, removeOut, err := tl.targetRemove(ctx, nil, targetRemoveInput{TargetIDArray: []string{" t1 ", "t2"}})
	if err != nil {
		t.Fatalf("targetRemove() error = %v", err)
	}
	wantRemove := adaptix.TargetsRemoveRequest{TargetIDs: []string{"t1", "t2"}}
	if got := lastMutationArg(t, fake, "RemoveTargets"); !reflect.DeepEqual(got, wantRemove) {
		t.Errorf("RemoveTargets arg = %#v, want %#v", got, wantRemove)
	}
	if removeOut.Action != "removed" || strings.Join(removeOut.TargetIDArray, ",") != "t1,t2" {
		t.Errorf("remove output = %+v", removeOut)
	}

	_, tagOut, err := tl.targetSetTag(ctx, nil, targetSetTagInput{IDArray: []string{"t1", " t2 "}, Tag: " tag1 "})
	if err != nil {
		t.Fatalf("targetSetTag() error = %v", err)
	}
	wantTag := adaptix.TargetsSetTagRequest{TargetIDs: []string{"t1", "t2"}, Tag: "tag1"}
	if got := lastMutationArg(t, fake, "SetTargetTags"); !reflect.DeepEqual(got, wantTag) {
		t.Errorf("SetTargetTags arg = %#v, want %#v", got, wantTag)
	}
	if tagOut.Action != "tag_set" || tagOut.Tag != "tag1" || strings.Join(tagOut.IDArray, ",") != "t1,t2" {
		t.Errorf("set tag output = %+v", tagOut)
	}

	t.Run("validation", func(t *testing.T) {
		if _, _, err := tl.targetAdd(ctx, nil, targetAddInput{}); err == nil {
			t.Error("targetAdd empty list error = nil, want error")
		}
		if _, _, err := tl.targetEdit(ctx, nil, targetEditInput{TargetID: " "}); err == nil {
			t.Error("targetEdit blank id error = nil, want error")
		}
		for _, ids := range [][]string{nil, {}, {"t1", " "}} {
			if _, _, err := tl.targetRemove(ctx, nil, targetRemoveInput{TargetIDArray: ids}); err == nil {
				t.Errorf("targetRemove(%v) error = nil, want error", ids)
			}
			if _, _, err := tl.targetSetTag(ctx, nil, targetSetTagInput{IDArray: ids}); err == nil {
				t.Errorf("targetSetTag(%v) error = nil, want error", ids)
			}
		}
	})

	t.Run("API error propagates", func(t *testing.T) {
		fakeErr := &fakeAPI{mutationErrs: map[string]error{"RemoveTargets": &adaptix.APIError{Message: "target not found"}}}
		tlErr := testTools(fakeErr, config.Config{})
		_, _, err := tlErr.targetRemove(ctx, nil, targetRemoveInput{TargetIDArray: []string{"t1"}})
		if !errors.Is(err, adaptix.ErrAPI) || !strings.Contains(err.Error(), "target not found") {
			t.Fatalf("error = %v, want ErrAPI", err)
		}
	})
}

func TestTunnelMutationTools(t *testing.T) {
	ctx := context.Background()
	fake := &fakeAPI{tunnelStartID: "tunnel-xyz"}
	tl := testTools(fake, config.Config{})

	res, socks5Out, err := tl.tunnelStartSocks5(ctx, nil, tunnelSocks5Input{
		AgentID: " agent-1 ", Listen: true, Desc: "socks", LHost: " 127.0.0.1 ", LPort: 1080,
		UseAuth: true, Username: "user1", Password: "pass1",
	})
	if err != nil {
		t.Fatalf("tunnelStartSocks5() error = %v", err)
	}
	wantSocks5 := adaptix.Socks5TunnelRequest{
		AgentID: "agent-1", Listen: true, Description: "socks", LHost: "127.0.0.1",
		LPort: 1080, UseAuth: true, Username: "user1", Password: "pass1",
	}
	if got := lastMutationArg(t, fake, "StartSocks5Tunnel"); !reflect.DeepEqual(got, wantSocks5) {
		t.Errorf("StartSocks5Tunnel arg = %#v, want %#v", got, wantSocks5)
	}
	if socks5Out != (tunnelMutationOutput{Action: "started", TunnelID: "tunnel-xyz"}) {
		t.Errorf("socks5 output = %+v", socks5Out)
	}
	text := resultText(t, res)
	for _, secret := range []string{"pass1", "user1"} {
		if strings.Contains(text, secret) {
			t.Errorf("socks5 result %q leaks auth value %q", text, secret)
		}
	}

	_, socks4Out, err := tl.tunnelStartSocks4(ctx, nil, tunnelSocks4Input{
		AgentID: "agent-1", Listen: false, Desc: "s4", LHost: "127.0.0.1", LPort: 1081,
	})
	if err != nil {
		t.Fatalf("tunnelStartSocks4() error = %v", err)
	}
	wantSocks4 := adaptix.Socks4TunnelRequest{
		AgentID: "agent-1", Listen: false, Description: "s4", LHost: "127.0.0.1", LPort: 1081,
	}
	if got := lastMutationArg(t, fake, "StartSocks4Tunnel"); !reflect.DeepEqual(got, wantSocks4) {
		t.Errorf("StartSocks4Tunnel arg = %#v, want %#v", got, wantSocks4)
	}
	if socks4Out.TunnelID != "tunnel-xyz" {
		t.Errorf("socks4 output = %+v", socks4Out)
	}

	_, lpfOut, err := tl.tunnelStartLocalPortForward(ctx, nil, tunnelLocalPortForwardInput{
		AgentID: "agent-1", Listen: true, Desc: "lpf", LHost: "127.0.0.1", LPort: 8080, THost: "10.0.0.9", TPort: 80,
	})
	if err != nil {
		t.Fatalf("tunnelStartLocalPortForward() error = %v", err)
	}
	wantLPF := adaptix.LocalPortForwardRequest{
		AgentID: "agent-1", Listen: true, Description: "lpf", LHost: "127.0.0.1",
		LPort: 8080, THost: "10.0.0.9", TPort: 80,
	}
	if got := lastMutationArg(t, fake, "StartLocalPortForwardTunnel"); !reflect.DeepEqual(got, wantLPF) {
		t.Errorf("StartLocalPortForwardTunnel arg = %#v, want %#v", got, wantLPF)
	}
	if lpfOut.Action != "started" || lpfOut.TunnelID != "tunnel-xyz" {
		t.Errorf("lpf output = %+v", lpfOut)
	}

	_, rpfOut, err := tl.tunnelStartRemotePortForward(ctx, nil, tunnelRemotePortForwardInput{
		AgentID: "agent-1", Listen: true, Desc: "rpf", Port: 9000, THost: "10.0.0.9", TPort: 3389,
	})
	if err != nil {
		t.Fatalf("tunnelStartRemotePortForward() error = %v", err)
	}
	wantRPF := adaptix.RemotePortForwardRequest{
		AgentID: "agent-1", Listen: true, Description: "rpf", Port: 9000, THost: "10.0.0.9", TPort: 3389,
	}
	if got := lastMutationArg(t, fake, "StartRemotePortForwardTunnel"); !reflect.DeepEqual(got, wantRPF) {
		t.Errorf("StartRemotePortForwardTunnel arg = %#v, want %#v", got, wantRPF)
	}
	if rpfOut.TunnelID != "tunnel-xyz" {
		t.Errorf("rpf output = %+v", rpfOut)
	}

	_, stopOut, err := tl.tunnelStop(ctx, nil, tunnelStopInput{TunnelID: " tunnel-xyz "})
	if err != nil {
		t.Fatalf("tunnelStop() error = %v", err)
	}
	wantStop := adaptix.TunnelStopRequest{TunnelID: "tunnel-xyz"}
	if got := lastMutationArg(t, fake, "StopTunnel"); !reflect.DeepEqual(got, wantStop) {
		t.Errorf("StopTunnel arg = %#v, want %#v", got, wantStop)
	}
	if stopOut != (tunnelMutationOutput{Action: "stopped", TunnelID: "tunnel-xyz"}) {
		t.Errorf("stop output = %+v", stopOut)
	}

	_, infoOut, err := tl.tunnelSetInfo(ctx, nil, tunnelSetInfoInput{TunnelID: " tunnel-xyz ", Info: "new info"})
	if err != nil {
		t.Fatalf("tunnelSetInfo() error = %v", err)
	}
	wantInfo := adaptix.TunnelSetInfoRequest{TunnelID: "tunnel-xyz", Info: "new info"}
	if got := lastMutationArg(t, fake, "SetTunnelInfo"); !reflect.DeepEqual(got, wantInfo) {
		t.Errorf("SetTunnelInfo arg = %#v, want %#v", got, wantInfo)
	}
	if infoOut != (tunnelMutationOutput{Action: "info_updated", TunnelID: "tunnel-xyz"}) {
		t.Errorf("set info output = %+v", infoOut)
	}

	t.Run("validation", func(t *testing.T) {
		if _, _, err := tl.tunnelStartSocks5(ctx, nil, tunnelSocks5Input{AgentID: " ", LHost: "h", LPort: 1080}); err == nil {
			t.Error("socks5 blank agent error = nil, want error")
		}
		if _, _, err := tl.tunnelStartSocks5(ctx, nil, tunnelSocks5Input{AgentID: "a", LHost: " ", LPort: 1080}); err == nil {
			t.Error("socks5 blank l_host error = nil, want error")
		}
		if _, _, err := tl.tunnelStartSocks5(ctx, nil, tunnelSocks5Input{AgentID: "a", LHost: "h", LPort: 0}); err == nil {
			t.Error("socks5 invalid port error = nil, want error")
		}
		if _, _, err := tl.tunnelStartSocks5(ctx, nil, tunnelSocks5Input{AgentID: "a", LHost: "h", LPort: 65536}); err == nil {
			t.Error("socks5 out-of-range port error = nil, want error")
		}
		if _, _, err := tl.tunnelStartSocks5(ctx, nil, tunnelSocks5Input{AgentID: "a", LHost: "h", LPort: 1080, UseAuth: true}); err == nil {
			t.Error("socks5 missing auth error = nil, want error")
		}
		if _, _, err := tl.tunnelStartSocks5(ctx, nil, tunnelSocks5Input{AgentID: "a", LHost: "h", LPort: 1080, UseAuth: true, Username: "u"}); err == nil {
			t.Error("socks5 missing password error = nil, want error")
		}
		if _, _, err := tl.tunnelStartSocks4(ctx, nil, tunnelSocks4Input{AgentID: "", LHost: "h", LPort: 1080}); err == nil {
			t.Error("socks4 blank agent error = nil, want error")
		}
		if _, _, err := tl.tunnelStartSocks4(ctx, nil, tunnelSocks4Input{AgentID: "a", LHost: "", LPort: 1080}); err == nil {
			t.Error("socks4 blank l_host error = nil, want error")
		}
		if _, _, err := tl.tunnelStartSocks4(ctx, nil, tunnelSocks4Input{AgentID: "a", LHost: "h", LPort: 70000}); err == nil {
			t.Error("socks4 invalid port error = nil, want error")
		}
		if _, _, err := tl.tunnelStartLocalPortForward(ctx, nil, tunnelLocalPortForwardInput{AgentID: "a", LHost: "h", LPort: 1, THost: "", TPort: 2}); err == nil {
			t.Error("lpf blank t_host error = nil, want error")
		}
		if _, _, err := tl.tunnelStartLocalPortForward(ctx, nil, tunnelLocalPortForwardInput{AgentID: "a", LHost: "h", LPort: 0, THost: "t", TPort: 2}); err == nil {
			t.Error("lpf invalid l_port error = nil, want error")
		}
		if _, _, err := tl.tunnelStartLocalPortForward(ctx, nil, tunnelLocalPortForwardInput{AgentID: "a", LHost: "h", LPort: 1, THost: "t", TPort: 0}); err == nil {
			t.Error("lpf invalid t_port error = nil, want error")
		}
		if _, _, err := tl.tunnelStartRemotePortForward(ctx, nil, tunnelRemotePortForwardInput{AgentID: "a", Port: 0, THost: "h", TPort: 1}); err == nil {
			t.Error("rpf invalid port error = nil, want error")
		}
		if _, _, err := tl.tunnelStartRemotePortForward(ctx, nil, tunnelRemotePortForwardInput{AgentID: "a", Port: 1, THost: "", TPort: 2}); err == nil {
			t.Error("rpf blank t_host error = nil, want error")
		}
		if _, _, err := tl.tunnelStartRemotePortForward(ctx, nil, tunnelRemotePortForwardInput{AgentID: "a", Port: 1, THost: "h", TPort: 70000}); err == nil {
			t.Error("rpf invalid t_port error = nil, want error")
		}
		if _, _, err := tl.tunnelStop(ctx, nil, tunnelStopInput{}); err == nil {
			t.Error("tunnelStop blank id error = nil, want error")
		}
		if _, _, err := tl.tunnelSetInfo(ctx, nil, tunnelSetInfoInput{TunnelID: " "}); err == nil {
			t.Error("tunnelSetInfo blank id error = nil, want error")
		}
	})

	t.Run("API error propagates", func(t *testing.T) {
		fakeErr := &fakeAPI{mutationErrs: map[string]error{"StartSocks5Tunnel": &adaptix.APIError{Message: "l_host is required"}}}
		tlErr := testTools(fakeErr, config.Config{})
		_, _, err := tlErr.tunnelStartSocks5(ctx, nil, tunnelSocks5Input{AgentID: "a", LHost: "h", LPort: 1080})
		if !errors.Is(err, adaptix.ErrAPI) || !strings.Contains(err.Error(), "l_host is required") {
			t.Fatalf("error = %v, want ErrAPI", err)
		}
	})
}

func TestServiceCallTool(t *testing.T) {
	ctx := context.Background()
	fake := &fakeAPI{}
	tl := testTools(fake, config.Config{})

	res, out, err := tl.serviceCall(ctx, nil, serviceCallInput{Service: " svc1 ", Command: " cmd1 ", Args: `{"x":1}`})
	if err != nil {
		t.Fatalf("serviceCall() error = %v", err)
	}
	want := adaptix.ServiceCallRequest{Service: "svc1", Command: "cmd1", Args: `{"x":1}`}
	if got := lastMutationArg(t, fake, "CallService"); !reflect.DeepEqual(got, want) {
		t.Errorf("CallService arg = %#v, want %#v", got, want)
	}
	if out != (serviceCallOutput{Service: "svc1", Command: "cmd1", Status: "dispatched"}) {
		t.Errorf("output = %+v", out)
	}
	if text := resultText(t, res); !strings.Contains(text, `"status":"dispatched"`) {
		t.Errorf("result text = %q", text)
	}

	t.Run("validation", func(t *testing.T) {
		if _, _, err := tl.serviceCall(ctx, nil, serviceCallInput{Service: " ", Command: "cmd"}); err == nil {
			t.Error("blank service error = nil, want error")
		}
		if _, _, err := tl.serviceCall(ctx, nil, serviceCallInput{Service: "svc", Command: " "}); err == nil {
			t.Error("blank command error = nil, want error")
		}
	})

	t.Run("API error propagates via MCP tool error", func(t *testing.T) {
		fakeErr := &fakeAPI{mutationErrs: map[string]error{"CallService": &adaptix.APIError{Message: "service not found"}}}
		srv, err := New(fakeErr, config.Config{}, "test")
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		session, callCtx := connectClient(t, srv)
		callRes, err := session.CallTool(callCtx, &mcp.CallToolParams{
			Name:      "adaptix_service_call",
			Arguments: map[string]any{"service": "missing", "command": "cmd"},
		})
		if err != nil {
			t.Fatalf("CallTool() protocol error = %v", err)
		}
		if !callRes.IsError {
			t.Fatal("CallTool() IsError = false, want true")
		}
		if text := resultText(t, callRes); !strings.Contains(text, "service not found") {
			t.Errorf("tool error = %q, want server message", text)
		}
	})
}

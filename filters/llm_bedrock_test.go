package filters

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"github.com/Matrix86/driplane/data"

	"github.com/mozilla-ai/any-llm-go/providers"
)

// mockConverse implements bedrockConverseAPI for testing
type mockConverse struct {
	out       *bedrockruntime.ConverseOutput
	err       error
	lastInput *bedrockruntime.ConverseInput
}

func (m *mockConverse) Converse(_ context.Context, in *bedrockruntime.ConverseInput, _ ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error) {
	m.lastInput = in
	return m.out, m.err
}

func textOutput(text string, stop types.StopReason) *bedrockruntime.ConverseOutput {
	return &bedrockruntime.ConverseOutput{
		Output: &types.ConverseOutputMemberMessage{Value: types.Message{
			Role:    types.ConversationRoleAssistant,
			Content: []types.ContentBlock{&types.ContentBlockMemberText{Value: text}},
		}},
		StopReason: stop,
		Usage: &types.TokenUsage{
			InputTokens:  aws.Int32(10),
			OutputTokens: aws.Int32(5),
			TotalTokens:  aws.Int32(15),
		},
	}
}

// isolateAWSEnv prevents the developer's AWS config/credentials from leaking into tests
func isolateAWSEnv(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(dir, "config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "credentials"))
	for _, k := range []string{"AWS_REGION", "AWS_DEFAULT_REGION", "AWS_PROFILE", "AWS_ACCESS_KEY_ID",
		"AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_BEARER_TOKEN_BEDROCK", "AWS_ENDPOINT_URL",
		"AWS_ENDPOINT_URL_BEDROCK_RUNTIME"} {
		t.Setenv(k, "")
	}
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
}

func TestBedrockConverseInput(t *testing.T) {
	temp, topP, maxTok := 0.5, 0.9, 256
	in, err := bedrockConverseInput(providers.CompletionParams{
		Model: "anthropic.claude-model",
		Messages: []providers.Message{
			{Role: providers.RoleSystem, Content: "be brief"},
			{Role: providers.RoleUser, Content: "hello"},
			{Role: providers.RoleAssistant, Content: "hi"},
			{Role: providers.RoleUser, Content: "bye"},
		},
		Temperature: &temp,
		TopP:        &topP,
		MaxTokens:   &maxTok,
		Stop:        []string{"END"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	if aws.ToString(in.ModelId) != "anthropic.claude-model" {
		t.Errorf("unexpected model id '%s'", aws.ToString(in.ModelId))
	}
	if len(in.System) != 1 || in.System[0].(*types.SystemContentBlockMemberText).Value != "be brief" {
		t.Errorf("unexpected system blocks: %#v", in.System)
	}
	if len(in.Messages) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(in.Messages))
	}
	expRoles := []types.ConversationRole{types.ConversationRoleUser, types.ConversationRoleAssistant, types.ConversationRoleUser}
	expText := []string{"hello", "hi", "bye"}
	for i, m := range in.Messages {
		if m.Role != expRoles[i] {
			t.Errorf("message %d: expected role %s, got %s", i, expRoles[i], m.Role)
		}
		if got := m.Content[0].(*types.ContentBlockMemberText).Value; got != expText[i] {
			t.Errorf("message %d: expected text '%s', got '%s'", i, expText[i], got)
		}
	}

	ic := in.InferenceConfig
	if ic == nil {
		t.Fatal("expected inference config")
	}
	if aws.ToFloat32(ic.Temperature) != 0.5 || aws.ToFloat32(ic.TopP) != 0.9 || aws.ToInt32(ic.MaxTokens) != 256 {
		t.Errorf("unexpected inference config: temp=%v topP=%v max=%v",
			aws.ToFloat32(ic.Temperature), aws.ToFloat32(ic.TopP), aws.ToInt32(ic.MaxTokens))
	}
	if len(ic.StopSequences) != 1 || ic.StopSequences[0] != "END" {
		t.Errorf("unexpected stop sequences: %v", ic.StopSequences)
	}
}

func TestBedrockConverseInputErrors(t *testing.T) {
	if _, err := bedrockConverseInput(providers.CompletionParams{}); err == nil {
		t.Error("expected error for missing model")
	}
	_, err := bedrockConverseInput(providers.CompletionParams{
		Model:    "m",
		Messages: []providers.Message{{Role: providers.RoleTool, Content: "x"}},
	})
	if err == nil {
		t.Error("expected error for unsupported role")
	}
}

func TestBedrockConverseInputNoInferenceConfig(t *testing.T) {
	in, err := bedrockConverseInput(providers.CompletionParams{
		Model:    "m",
		Messages: []providers.Message{{Role: providers.RoleUser, Content: "x"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if in.InferenceConfig != nil {
		t.Error("expected nil inference config")
	}
}

func TestBedrockCompletion(t *testing.T) {
	out := textOutput("Hello ", types.StopReasonEndTurn)
	msg := out.Output.(*types.ConverseOutputMemberMessage)
	msg.Value.Content = append(msg.Value.Content, &types.ContentBlockMemberText{Value: "world"})

	mock := &mockConverse{out: out}
	p := &bedrockProvider{client: mock}

	resp, err := p.Completion(context.Background(), providers.CompletionParams{
		Model:    "amazon.nova-pro-v1:0",
		Messages: []providers.Message{{Role: providers.RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if p.Name() != "bedrock" {
		t.Errorf("unexpected name '%s'", p.Name())
	}
	if resp.Model != "amazon.nova-pro-v1:0" {
		t.Errorf("unexpected model '%s'", resp.Model)
	}
	if got := resp.Choices[0].Message.ContentString(); got != "Hello world" {
		t.Errorf("expected 'Hello world', got '%s'", got)
	}
	if resp.Choices[0].FinishReason != providers.FinishReasonStop {
		t.Errorf("unexpected finish reason '%s'", resp.Choices[0].FinishReason)
	}
	if resp.Usage == nil || resp.Usage.PromptTokens != 10 || resp.Usage.CompletionTokens != 5 || resp.Usage.TotalTokens != 15 {
		t.Errorf("unexpected usage: %+v", resp.Usage)
	}
}

func TestBedrockCompletionErrors(t *testing.T) {
	p := &bedrockProvider{client: &mockConverse{err: fmt.Errorf("access denied")}}
	params := providers.CompletionParams{Model: "m", Messages: []providers.Message{{Role: providers.RoleUser, Content: "x"}}}
	if _, err := p.Completion(context.Background(), params); err == nil || !strings.Contains(err.Error(), "access denied") {
		t.Errorf("expected client error to be propagated, got %v", err)
	}

	p = &bedrockProvider{client: &mockConverse{out: &bedrockruntime.ConverseOutput{}}}
	if _, err := p.Completion(context.Background(), params); err == nil {
		t.Error("expected error for missing output message")
	}
}

func TestBedrockFinishReason(t *testing.T) {
	cases := map[types.StopReason]string{
		types.StopReasonEndTurn:                    providers.FinishReasonStop,
		types.StopReasonStopSequence:               providers.FinishReasonStop,
		types.StopReasonMaxTokens:                  providers.FinishReasonLength,
		types.StopReasonModelContextWindowExceeded: providers.FinishReasonLength,
		types.StopReasonToolUse:                    providers.FinishReasonToolCalls,
		types.StopReasonGuardrailIntervened:        providers.FinishReasonContentFilter,
		types.StopReasonContentFiltered:            providers.FinishReasonContentFilter,
		types.StopReason("something_new"):          "something_new",
	}
	for in, exp := range cases {
		if got := bedrockFinishReason(in); got != exp {
			t.Errorf("%s: expected '%s', got '%s'", in, exp, got)
		}
	}
}

func TestBedrockCompletionStream(t *testing.T) {
	p := &bedrockProvider{client: &mockConverse{out: textOutput("streamed", types.StopReasonMaxTokens)}}
	chunks, errs := p.CompletionStream(context.Background(), providers.CompletionParams{
		Model:    "m",
		Messages: []providers.Message{{Role: providers.RoleUser, Content: "x"}},
	})

	var got []providers.ChatCompletionChunk
	for c := range chunks {
		got = append(got, c)
	}
	if err := <-errs; err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if len(got) != 1 || got[0].Choices[0].Delta.Content != "streamed" || got[0].Choices[0].FinishReason != providers.FinishReasonLength {
		t.Errorf("unexpected chunks: %+v", got)
	}

	p = &bedrockProvider{client: &mockConverse{err: fmt.Errorf("boom")}}
	chunks, errs = p.CompletionStream(context.Background(), providers.CompletionParams{
		Model:    "m",
		Messages: []providers.Message{{Role: providers.RoleUser, Content: "x"}},
	})
	for range chunks {
		t.Error("expected no chunks on error")
	}
	if err := <-errs; err == nil {
		t.Error("expected error")
	}
}

func TestNewBedrockProviderMissingRegion(t *testing.T) {
	isolateAWSEnv(t)
	_, err := newBedrockProvider(map[string]string{})
	if err == nil || !strings.Contains(err.Error(), "region") {
		t.Errorf("expected region error, got %v", err)
	}
}

func TestNewBedrockProviderPartialStaticCredentials(t *testing.T) {
	isolateAWSEnv(t)
	_, err := newBedrockProvider(map[string]string{"aws_region": "us-east-1", "aws_access_key_id": "AKIA"})
	if err == nil {
		t.Error("expected error when only access key id is set")
	}
	_, err = newBedrockProvider(map[string]string{"aws_region": "us-east-1", "aws_secret_access_key": "secret"})
	if err == nil {
		t.Error("expected error when only secret access key is set")
	}
}

func TestNewBedrockProviderRegionFromEnv(t *testing.T) {
	isolateAWSEnv(t)
	t.Setenv("AWS_REGION", "eu-west-1")
	if _, err := newBedrockProvider(map[string]string{}); err != nil {
		t.Errorf("unexpected error: %s", err)
	}
}

func TestNewBedrockProviderUnknownProfile(t *testing.T) {
	isolateAWSEnv(t)
	_, err := newBedrockProvider(map[string]string{"aws_region": "us-east-1", "aws_profile": "does-not-exist"})
	if err == nil {
		t.Error("expected error for unknown profile")
	}
}

// fakeBedrockServer emulates the Converse endpoint and records the request
type fakeBedrockServer struct {
	*httptest.Server
	path, auth string
	body       map[string]any
}

func newFakeBedrockServer(t *testing.T) *fakeBedrockServer {
	f := &fakeBedrockServer{}
	// TLS is required: the SDK refuses to send bearer tokens over plain HTTP
	f.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.path = r.URL.EscapedPath()
		f.auth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &f.body)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Amzn-Requestid", "req-123")
		_, _ = io.WriteString(w, `{"output":{"message":{"role":"assistant","content":[{"text":"pong"}]}},`+
			`"stopReason":"end_turn","usage":{"inputTokens":3,"outputTokens":1,"totalTokens":4},"metrics":{"latencyMs":5}}`)
	}))
	bedrockHTTPClient = f.Client()
	t.Cleanup(func() {
		bedrockHTTPClient = nil
		f.Close()
	})
	return f
}

func TestLLMFilterBedrockStaticCredentials(t *testing.T) {
	isolateAWSEnv(t)
	srv := newFakeBedrockServer(t)

	filter, err := NewLLMFilter(map[string]string{
		"provider":              "bedrock",
		"model":                 "us.anthropic.claude-test-v1:0",
		"prompt":                "{{ .main }}",
		"system_prompt":         "be brief",
		"aws_region":            "us-east-1",
		"aws_access_key_id":     "AKIDEXAMPLE",
		"aws_secret_access_key": "secret",
		"api_url":               srv.URL,
	})
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	msg := data.NewMessage("ping")
	ok, err := filter.(*LLM).DoFilter(msg)
	if err != nil || !ok {
		t.Fatalf("unexpected result: ok=%v err=%v", ok, err)
	}

	if srv.path != "/model/us.anthropic.claude-test-v1%3A0/converse" {
		t.Errorf("unexpected request path '%s'", srv.path)
	}
	if !strings.HasPrefix(srv.auth, "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/") {
		t.Errorf("expected SigV4 auth, got '%s'", srv.auth)
	}
	if sys, _ := json.Marshal(srv.body["system"]); string(sys) != `[{"text":"be brief"}]` {
		t.Errorf("unexpected system in request: %s", sys)
	}
	if inf, ok := srv.body["inferenceConfig"].(map[string]any); !ok || inf["maxTokens"] != float64(1024) {
		t.Errorf("unexpected inferenceConfig in request: %v", srv.body["inferenceConfig"])
	}

	if msg.GetMessage() != "pong" {
		t.Errorf("expected 'pong', got '%s'", msg.GetMessage())
	}
	if msg.GetExtra()["llm_total_tokens"] != "4" {
		t.Errorf("expected llm_total_tokens '4', got '%s'", msg.GetExtra()["llm_total_tokens"])
	}
	if msg.GetExtra()["llm_model"] != "us.anthropic.claude-test-v1:0" {
		t.Errorf("unexpected llm_model '%s'", msg.GetExtra()["llm_model"])
	}
}

func TestLLMFilterBedrockAPIKey(t *testing.T) {
	isolateAWSEnv(t)
	srv := newFakeBedrockServer(t)

	filter, err := NewLLMFilter(map[string]string{
		"provider":   "bedrock",
		"model":      "amazon.nova-micro-v1:0",
		"prompt":     "{{ .main }}",
		"aws_region": "us-west-2",
		"api_key":    "bedrock-api-key",
		"api_url":    srv.URL,
	})
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	msg := data.NewMessage("ping")
	if ok, err := filter.(*LLM).DoFilter(msg); err != nil || !ok {
		t.Fatalf("unexpected result: ok=%v err=%v", ok, err)
	}
	if srv.auth != "Bearer bedrock-api-key" {
		t.Errorf("expected bearer auth, got '%s'", srv.auth)
	}
	if msg.GetMessage() != "pong" {
		t.Errorf("expected 'pong', got '%s'", msg.GetMessage())
	}
}

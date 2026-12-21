package filters

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsmiddleware "github.com/aws/aws-sdk-go-v2/aws/middleware"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	"github.com/aws/smithy-go/auth/bearer"

	"github.com/mozilla-ai/any-llm-go/providers"
)

const bedrockProviderName = "bedrock"

// bedrockHTTPClient overrides the HTTP client used by the Bedrock provider
// when set. Only meant for tests.
var bedrockHTTPClient aws.HTTPClient

// bedrockConverseAPI is the subset of the Bedrock Runtime client used by the
// provider. It allows replacing the client with a mock in tests.
type bedrockConverseAPI interface {
	Converse(ctx context.Context, params *bedrockruntime.ConverseInput, optFns ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error)
}

// bedrockProvider implements providers.Provider on top of the Amazon Bedrock
// Converse API, which offers a single interface to every chat model hosted on
// Bedrock (Anthropic Claude, Amazon Nova, Meta Llama, Mistral, Cohere, ...).
type bedrockProvider struct {
	client bedrockConverseAPI
}

var _ providers.Provider = (*bedrockProvider)(nil)

// newBedrockProvider builds a Bedrock provider from the llm filter parameters.
//
// Authentication, in order of precedence:
//   - api_key: a Bedrock API key (bearer token)
//   - aws_access_key_id / aws_secret_access_key (/ aws_session_token): static credentials
//   - the default AWS credential chain (env vars, aws_profile / shared config, SSO, IAM roles)
func newBedrockProvider(p map[string]string) (*bedrockProvider, error) {
	var loadOpts []func(*awsconfig.LoadOptions) error

	if v := p["aws_region"]; v != "" {
		loadOpts = append(loadOpts, awsconfig.WithRegion(v))
	}
	if v := p["aws_profile"]; v != "" {
		loadOpts = append(loadOpts, awsconfig.WithSharedConfigProfile(v))
	}

	accessKey, secretKey := p["aws_access_key_id"], p["aws_secret_access_key"]
	if (accessKey == "") != (secretKey == "") {
		return nil, fmt.Errorf("both 'aws_access_key_id' and 'aws_secret_access_key' must be set")
	}
	if accessKey != "" {
		loadOpts = append(loadOpts, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(accessKey, secretKey, p["aws_session_token"]),
		))
	}

	cfg, err := awsconfig.LoadDefaultConfig(context.Background(), loadOpts...)
	if err != nil {
		return nil, fmt.Errorf("loading AWS configuration: %s", err)
	}
	if cfg.Region == "" {
		return nil, fmt.Errorf("AWS region not set: use 'aws_region' or the AWS_REGION environment variable")
	}

	apiKey := p["api_key"]
	endpoint := p["api_url"]
	client := bedrockruntime.NewFromConfig(cfg, func(o *bedrockruntime.Options) {
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
		}
		if bedrockHTTPClient != nil {
			o.HTTPClient = bedrockHTTPClient
		}
		if apiKey != "" {
			o.BearerAuthTokenProvider = bearer.TokenProviderFunc(func(context.Context) (bearer.Token, error) {
				return bearer.Token{Value: apiKey}, nil
			})
			o.AuthSchemePreference = []string{"httpBearerAuth"}
		}
	})

	return &bedrockProvider{client: client}, nil
}

// Name returns the provider identifier.
func (b *bedrockProvider) Name() string { return bedrockProviderName }

// Completion performs a chat completion through the Bedrock Converse API.
func (b *bedrockProvider) Completion(ctx context.Context, params providers.CompletionParams) (*providers.ChatCompletion, error) {
	input, err := bedrockConverseInput(params)
	if err != nil {
		return nil, err
	}

	out, err := b.client.Converse(ctx, input)
	if err != nil {
		return nil, err
	}

	return bedrockChatCompletion(params.Model, out)
}

// CompletionStream is not natively implemented: it performs a regular
// completion and delivers the whole response as a single chunk.
func (b *bedrockProvider) CompletionStream(ctx context.Context, params providers.CompletionParams) (<-chan providers.ChatCompletionChunk, <-chan error) {
	chunks := make(chan providers.ChatCompletionChunk, 1)
	errs := make(chan error, 1)

	go func() {
		defer close(chunks)
		defer close(errs)

		resp, err := b.Completion(ctx, params)
		if err != nil {
			errs <- err
			return
		}

		chunk := providers.ChatCompletionChunk{
			ID:      resp.ID,
			Object:  "chat.completion.chunk",
			Created: resp.Created,
			Model:   resp.Model,
			Usage:   resp.Usage,
		}
		for _, c := range resp.Choices {
			chunk.Choices = append(chunk.Choices, providers.ChunkChoice{
				Index: c.Index,
				Delta: providers.ChunkDelta{
					Role:    c.Message.Role,
					Content: c.Message.ContentString(),
				},
				FinishReason: c.FinishReason,
			})
		}
		chunks <- chunk
	}()

	return chunks, errs
}

// bedrockConverseInput converts any-llm completion params to a Converse request.
func bedrockConverseInput(params providers.CompletionParams) (*bedrockruntime.ConverseInput, error) {
	if params.Model == "" {
		return nil, fmt.Errorf("bedrock: model is required")
	}

	input := &bedrockruntime.ConverseInput{
		ModelId: aws.String(params.Model),
	}

	for _, m := range params.Messages {
		text := m.ContentString()
		switch m.Role {
		case providers.RoleSystem:
			input.System = append(input.System, &types.SystemContentBlockMemberText{Value: text})
		case providers.RoleUser, providers.RoleAssistant:
			role := types.ConversationRoleUser
			if m.Role == providers.RoleAssistant {
				role = types.ConversationRoleAssistant
			}
			input.Messages = append(input.Messages, types.Message{
				Role:    role,
				Content: []types.ContentBlock{&types.ContentBlockMemberText{Value: text}},
			})
		default:
			return nil, fmt.Errorf("bedrock: unsupported message role '%s'", m.Role)
		}
	}

	inf := &types.InferenceConfiguration{}
	hasInf := false
	if params.Temperature != nil {
		inf.Temperature = aws.Float32(float32(*params.Temperature))
		hasInf = true
	}
	if params.TopP != nil {
		inf.TopP = aws.Float32(float32(*params.TopP))
		hasInf = true
	}
	if params.MaxTokens != nil {
		inf.MaxTokens = aws.Int32(int32(*params.MaxTokens))
		hasInf = true
	}
	if len(params.Stop) > 0 {
		inf.StopSequences = params.Stop
		hasInf = true
	}
	if hasInf {
		input.InferenceConfig = inf
	}

	return input, nil
}

// bedrockChatCompletion converts a Converse response to an any-llm completion.
func bedrockChatCompletion(model string, out *bedrockruntime.ConverseOutput) (*providers.ChatCompletion, error) {
	msgOut, ok := out.Output.(*types.ConverseOutputMemberMessage)
	if !ok {
		return nil, fmt.Errorf("bedrock: unexpected response output type %T", out.Output)
	}

	var sb strings.Builder
	for _, block := range msgOut.Value.Content {
		if t, ok := block.(*types.ContentBlockMemberText); ok {
			sb.WriteString(t.Value)
		}
	}

	resp := &providers.ChatCompletion{
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   model,
		Choices: []providers.Choice{{
			Index: 0,
			Message: providers.Message{
				Role:    providers.RoleAssistant,
				Content: sb.String(),
			},
			FinishReason: bedrockFinishReason(out.StopReason),
		}},
	}

	if id, ok := awsmiddleware.GetRequestIDMetadata(out.ResultMetadata); ok {
		resp.ID = id
	}

	if out.Usage != nil {
		resp.Usage = &providers.Usage{
			PromptTokens:     int(aws.ToInt32(out.Usage.InputTokens)),
			CompletionTokens: int(aws.ToInt32(out.Usage.OutputTokens)),
			TotalTokens:      int(aws.ToInt32(out.Usage.TotalTokens)),
		}
	}

	return resp, nil
}

// bedrockFinishReason maps a Bedrock stop reason to an OpenAI-style finish reason.
func bedrockFinishReason(r types.StopReason) string {
	switch r {
	case types.StopReasonEndTurn, types.StopReasonStopSequence:
		return providers.FinishReasonStop
	case types.StopReasonMaxTokens, types.StopReasonModelContextWindowExceeded:
		return providers.FinishReasonLength
	case types.StopReasonToolUse:
		return providers.FinishReasonToolCalls
	case types.StopReasonGuardrailIntervened, types.StopReasonContentFiltered:
		return providers.FinishReasonContentFilter
	default:
		return string(r)
	}
}

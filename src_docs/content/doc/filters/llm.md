---
title: "LLM"
date: 2026-03-06T00:00:00+00:00
draft: false
---

## LLM

This filter sends the received `Message` to a Large Language Model (LLM) and propagates the response. It uses [any-llm-go](https://github.com/mozilla-ai/any-llm-go) to support multiple LLM providers through a unified interface.

Both the `prompt` and `system_prompt` parameters support [templates](en/doc/rules/templates/), allowing you to dynamically compose prompts using the `main` field and any extra fields of the incoming `Message`.

### Supported Providers

OpenAI, Anthropic, Ollama, DeepSeek, Groq, Mistral, Gemini, llama.cpp, Llamafile, Z.ai, [any-llm gateway](https://github.com/mozilla-ai/any-llm) and Amazon Bedrock.

Any other OpenAI-compatible service (OpenRouter, Together, vLLM, LM Studio, ...) can be used with `provider="openai"` and its endpoint in `api_url`.

### Parameters

| Parameter         | Type     | Default  | Description                                                                                                                                          |
|-------------------|----------|----------|------------------------------------------------------------------------------------------------------------------------------------------------------|
| **model**         | _STRING_ |          | **(required)** The model name to use (e.g. `"gpt-4"`, `"claude-3-opus-20240229"`, `"llama3"`)                                                       |
| **prompt**        | _STRING_ |          | **(required)** The user prompt sent to the LLM. Supports [templates](en/doc/rules/templates/) with `Message` fields             |
| **system_prompt** | _STRING_ | empty    | An optional system prompt. Supports [templates](en/doc/rules/templates/) with `Message` fields                                  |
| **provider**      | _STRING_ | "openai" | The LLM provider to use: `openai`, `anthropic`, `ollama`, `deepseek`, `groq`, `mistral`, `gemini`, `llamacpp`, `llamafile`, `zai`, `gateway`, `bedrock` |
| **api_key**       | _STRING_ | empty    | API key for the provider (required for cloud providers like OpenAI, Anthropic, etc.). With `gateway` it is the gateway key; with `bedrock` it is a Bedrock API key |
| **api_url**       | _STRING_ | empty    | Custom base URL for the API endpoint (useful for proxies or self-hosted instances; with `bedrock` it overrides the Bedrock Runtime endpoint, e.g. a VPC endpoint) |
| **target**        | _STRING_ | "main"   | The field of the `Message` where the LLM response will be stored. Use `"main"` to replace the message content, or any other name to set an extra field |
| **temperature**   | _FLOAT_  | 0.7      | Sampling temperature for the model (higher values produce more random output)                                                                        |
| **max_tokens**    | _INT_    | 1024     | Maximum number of tokens to generate in the response                                                                                                 |

{{< notice info "Example" >}}
`... | llm(model="gpt-4", prompt="Summarize: {{ .main }}", api_key="sk-...", provider="openai") | ...`
{{< /notice >}}

### Amazon Bedrock

With `provider="bedrock"` the filter uses the Bedrock [Converse API](https://docs.aws.amazon.com/bedrock/latest/userguide/conversation-inference.html) through the AWS SDK, so every chat model available on Bedrock (Anthropic Claude, Amazon Nova, Meta Llama, Mistral, Cohere, ...) can be used. The `model` parameter is a Bedrock model ID or inference profile ID (e.g. `amazon.nova-pro-v1:0`, `us.anthropic.claude-sonnet-4-20250514-v1:0`).

The following additional parameters are available:

| Parameter                 | Type     | Default | Description                                                                                    |
|---------------------------|----------|---------|------------------------------------------------------------------------------------------------|
| **aws_region**            | _STRING_ | empty   | AWS region (e.g. `us-east-1`). Required unless set via `AWS_REGION` or the AWS profile         |
| **aws_profile**           | _STRING_ | empty   | Named profile from the AWS shared config/credentials files                                     |
| **aws_access_key_id**     | _STRING_ | empty   | Static access key ID (must be used together with `aws_secret_access_key`)                      |
| **aws_secret_access_key** | _STRING_ | empty   | Static secret access key                                                                       |
| **aws_session_token**     | _STRING_ | empty   | Optional session token for temporary static credentials                                        |

Authentication is resolved in this order:

1. `api_key`: a [Bedrock API key](https://docs.aws.amazon.com/bedrock/latest/userguide/api-keys.html), sent as a bearer token (the `AWS_BEARER_TOKEN_BEDROCK` environment variable is honored too);
2. `aws_access_key_id` / `aws_secret_access_key` / `aws_session_token`;
3. the default AWS credential chain: environment variables, `aws_profile` / shared config, SSO, IAM roles for EC2, ECS and EKS.

{{< notice info "Example" >}}
`... | llm(provider="bedrock", model="us.anthropic.claude-sonnet-4-20250514-v1:0", aws_region="us-east-1", prompt="Summarize: {{ .main }}") | ...`
{{< /notice >}}

### Output

The LLM response text is placed in the field specified by `target` (default: `main`). The following extra fields are set on the output `Message`:

| Extra Field              | Description                                  |
|--------------------------|----------------------------------------------|
| **llm_model**            | The model name returned by the provider      |
| **llm_prompt_tokens**    | Number of tokens in the prompt               |
| **llm_completion_tokens**| Number of tokens in the completion           |
| **llm_total_tokens**     | Total tokens used (prompt + completion)      |
| **llm_raw_response**     | The full JSON response from the provider     |

{{< notice warning "ATTENTION" >}}
The `Message` is dropped if the LLM request fails or returns no response choices.
{{< /notice >}}

### Examples

Using OpenAI to summarize text:

{{< notice info "Example" >}}
`... | llm(model="gpt-4", prompt="Summarize the following text:\n{{ .main }}", system_prompt="You are a helpful assistant.", api_key="sk-...", provider="openai") | ...`
{{< /notice >}}

Using a local Ollama instance:

{{< notice info "Example" >}}
`... | llm(model="llama3", prompt="{{ .main }}", provider="ollama", api_url="http://localhost:11434") | ...`
{{< /notice >}}

Using Amazon Bedrock with a named AWS profile:

{{< notice info "Example" >}}
`... | llm(model="amazon.nova-pro-v1:0", prompt="{{ .main }}", provider="bedrock", aws_region="eu-west-1", aws_profile="prod") | ...`
{{< /notice >}}

Using templates with extra fields and a custom target:

{{< notice info "Example" >}}
`... | llm(model="gpt-4", prompt="Translate '{{ .main }}' to {{ .language }}", target="translation", api_key="sk-...", provider="openai") | ...`
{{< /notice >}}

package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

func main() {
	var prompt string
	flag.StringVar(&prompt, "p", "", "Prompt to send to LLM")
	flag.Parse()

	if prompt == "" {
		panic("Prompt must not be empty")
	}

	// CodeCrafters sets OPENROUTER_API_KEY and OPENROUTER_BASE_URL when it runs your tests.
	// To run your program locally, set OPENROUTER_API_KEY to your own OpenRouter key.
	apiKey := os.Getenv("OPENROUTER_API_KEY")
	baseUrl := os.Getenv("OPENROUTER_BASE_URL")
	if baseUrl == "" {
		baseUrl = "https://openrouter.ai/api/v1"
	}

	// CodeCrafters sets OPENROUTER_MODEL to anthropic/claude-haiku-4.5 when it runs your tests. Locally, you can set it to any model.
	model := os.Getenv("OPENROUTER_MODEL")
	if model == "" {
		model = "anthropic/claude-haiku-4.5"
	}

	if apiKey == "" {
		panic("OPENROUTER_API_KEY is not set. CodeCrafters sets it when you run `codecrafters test` or `codecrafters submit`. To run your program directly, set it to your own OpenRouter key.")
	}

	client := openai.NewClient(option.WithAPIKey(apiKey), option.WithBaseURL(baseUrl))

	tools := []openai.ChatCompletionToolUnionParam{
		openai.ChatCompletionFunctionTool(openai.FunctionDefinitionParam{
			Name:        "Read",
			Description: openai.String("Read and return the contents of a file"),
			Parameters: openai.FunctionParameters{
				"type": "object",
				"properties": map[string]any{
					"file_path": map[string]any{
						"type":        "string",
						"description": "The path to the file to read",
					},
				},
				"required": []string{"file_path"},
			},
		}),
		openai.ChatCompletionFunctionTool(openai.FunctionDefinitionParam{
			Name:        "Write",
			Description: openai.String("Write content to a file"),
			Parameters: openai.FunctionParameters{
				"type":     "object",
				"required": []string{"file_path", "content"},
				"properties": map[string]any{
					"file_path": map[string]any{
						"type":        "string",
						"description": "The path of the file to write to",
					},
					"content": map[string]any{
						"type":        "string",
						"description": "The content to write to the file",
					},
				},
			},
		}),
		openai.ChatCompletionFunctionTool(openai.FunctionDefinitionParam{
			Name:        "Bash",
			Description: openai.String("Execute a shell command"),
			Parameters: openai.FunctionParameters{
				"type":     "object",
				"required": []string{"command"},
				"properties": map[string]any{
					"command": map[string]any{
						"type":        "string",
						"description": "The command to execute",
					},
				},
			},
		}),
	}

	// The conversation so far. It grows with every turn of the loop.
	// Level 1: every skill's name and description goes in the system message.
	// Level 2: a "/name" prompt is replaced by that one skill's body.
	var messages []openai.ChatCompletionMessageParamUnion
	if skills := discoverSkills(); len(skills) > 0 {
		messages = append(messages, openai.SystemMessage(skillsSystemPrompt(skills)))
	}
	messages = append(messages, openai.UserMessage(expandSlashCommand(prompt)))

	for {
		resp, err := client.Chat.Completions.New(context.Background(),
			openai.ChatCompletionNewParams{
				Model:    model,
				Messages: messages,
				Tools:    tools,
			},
		)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		if len(resp.Choices) == 0 {
			panic("No choices in response")
		}

		message := resp.Choices[0].Message
		messages = append(messages, message.ToParam())

		// No tool requested: this is the final answer.
		if len(message.ToolCalls) == 0 {
			fmt.Print(message.Content)
			return
		}

		for _, toolCall := range message.ToolCalls {
			fmt.Fprintf(os.Stderr, "tool call: %s %s\n", toolCall.Function.Name, toolCall.Function.Arguments)
			result := executeTool(toolCall.Function.Name, toolCall.Function.Arguments)
			messages = append(messages, openai.ToolMessage(result, toolCall.ID))
		}
	}
}

// executeTool runs one tool and returns its result as text for the model.
// Errors are returned as text too, so the model can see them and recover.
func executeTool(name, arguments string) string {
	switch name {
	case "Read":
		var args struct {
			FilePath string `json:"file_path"`
		}
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return fmt.Sprintf("error: invalid Read arguments: %v", err)
		}
		contents, err := os.ReadFile(args.FilePath)
		if err != nil {
			return fmt.Sprintf("error: %v", err)
		}
		return string(contents)
	case "Write":
		var args struct {
			FilePath string `json:"file_path"`
			Content  string `json:"content"`
		}
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return fmt.Sprintf("error: invalid Write arguments: %v", err)
		}
		// Create missing parent folders so writes to new paths work.
		if err := os.MkdirAll(filepath.Dir(args.FilePath), 0o755); err != nil {
			return fmt.Sprintf("error: %v", err)
		}
		// WriteFile creates the file if missing and overwrites it if it exists.
		if err := os.WriteFile(args.FilePath, []byte(args.Content), 0o644); err != nil {
			return fmt.Sprintf("error: %v", err)
		}
		return fmt.Sprintf("Wrote %d bytes to %s", len(args.Content), args.FilePath)
	case "Bash":
		var args struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return fmt.Sprintf("error: invalid Bash arguments: %v", err)
		}
		// CombinedOutput captures stdout and stderr together, in order.
		output, err := exec.Command("sh", "-c", args.Command).CombinedOutput()
		if err != nil {
			// Non-zero exit or failure to start: include the output and the error.
			return fmt.Sprintf("%s\nerror: %v", output, err)
		}
		return string(output)
	default:
		return fmt.Sprintf("error: unknown tool %q", name)
	}
}

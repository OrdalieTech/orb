package questions

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"sort"

	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/internal/jsonschema"
)

// choice is a titled value of a form's field.
type choice struct{ Const, Title string }

// Elicit answers an MCP elicitation request (a form or a link) through Ask. The answers stay with the
// request, never in the transcript.
func Elicit(ctx context.Context, raw json.RawMessage, input extensions.InputHandler, panel Panel) map[string]any {
	cancel := map[string]any{"action": "cancel"}
	var request struct {
		ServerName, Message, Mode, URL string
		Schema                         json.RawMessage `json:"requestedSchema"`
	}
	if len(raw) > 64<<10 || json.Unmarshal(raw, &request) != nil {
		return cancel
	}
	if request.Mode == "url" {
		link, err := url.Parse(request.URL)
		if err != nil || (link.Scheme != "https" && link.Scheme != "http") || link.Host == "" || link.User != nil {
			return cancel
		}
		answer, err := Ask(ctx, Request{Questions: []Question{{ID: "url", Header: fmt.Sprintf("%.128s", request.ServerName), Question: fmt.Sprintf("%.1500s\n\nOpen this link in your browser, complete the request, then continue:\n%s", request.Message, request.URL), Options: []Option{{Label: "Continue"}, {Label: "Decline"}}}}}, input, panel)
		if err != nil || answer.Cancelled {
			return cancel
		}
		if slices.Equal(answer.Answers[0].Selected, []string{"Continue"}) {
			return map[string]any{"action": "accept"}
		}
		return map[string]any{"action": "decline"}
	}
	if request.Mode != "" && request.Mode != "form" {
		return cancel
	}
	var schema struct {
		Type       string
		Properties map[string]json.RawMessage
		Required   []string
	}
	if json.Unmarshal(request.Schema, &schema) != nil || schema.Type != "object" || len(schema.Properties) > 32 {
		return cancel
	}
	if len(schema.Properties) == 0 {
		answer, err := Ask(ctx, Request{Questions: []Question{{ID: "confirm", Header: fmt.Sprintf("%.128s", request.ServerName), Question: fmt.Sprintf("%.4000s", request.Message), Options: []Option{{Label: "Continue"}, {Label: "Decline"}}}}}, input, panel)
		if err != nil || answer.Cancelled {
			return cancel
		}
		if slices.Equal(answer.Answers[0].Selected, []string{"Continue"}) {
			return map[string]any{"action": "accept", "content": map[string]any{}}
		}
		return map[string]any{"action": "decline"}
	}
	keys := make([]string, 0, len(schema.Properties))
	for key := range schema.Properties {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	content := map[string]any{}
	for _, key := range keys {
		var field struct {
			Type, Title, Description string
			Enum                     []string
			OneOf                    []choice
			Items                    struct {
				Enum  []string
				AnyOf []choice
			}
		}
		if json.Unmarshal(schema.Properties[key], &field) != nil {
			return cancel
		}
		label := field.Title
		if label == "" {
			label = key
		}
		q := Question{ID: "field", Header: fmt.Sprintf("%.128s", request.ServerName), Question: fmt.Sprintf("%.800s\n\n%.256s\n%.1500s", request.Message, label, field.Description)}
		// A titled choice is shown by its title and answered by its value.
		values := map[string]string{}
		titles := func(choices []choice) (labels []string) {
			for _, choice := range choices {
				label := cmp.Or(choice.Title, choice.Const)
				values[label] = choice.Const
				labels = append(labels, label)
			}
			return labels
		}
		enum := append(field.Enum, titles(field.OneOf)...)
		field.Items.Enum = append(field.Items.Enum, titles(field.Items.AnyOf)...)
		if field.Type == "boolean" {
			enum = []string{"true", "false"}
		}
		if field.Type == "array" && len(field.Items.Enum) > 0 && len(field.Items.Enum) <= 7 {
			enum = field.Items.Enum
			q.MultiSelect = true
		}
		if len(enum) <= 7 {
			for _, option := range enum {
				q.Options = append(q.Options, Option{Label: option})
			}
		}
		skip := "Skip this field"
		for slices.Contains(enum, skip) {
			skip += " ·"
		}
		optional := !slices.Contains(schema.Required, key)
		if optional {
			q.Options = append(q.Options, Option{Label: skip})
		}
		if field.Type == "array" || field.Type == "object" {
			q.Question += "\nFor a custom answer, enter JSON."
		}
		base := q.Question
		for {
			if ctx.Err() != nil {
				return cancel
			}
			answer, err := Ask(ctx, Request{Questions: []Question{q}}, input, panel)
			if err != nil || answer.Cancelled {
				return cancel
			}
			a := answer.Answers[0]
			for i, label := range a.Selected {
				if value, titled := values[label]; titled {
					a.Selected[i] = value
				}
			}
			if optional && slices.Equal(a.Selected, []string{skip}) {
				break
			}
			var value any = a.Custom
			if q.MultiSelect && a.Custom == "" {
				value = a.Selected
			} else if len(a.Selected) == 1 {
				value = a.Selected[0]
			} else if field.Type == "array" || field.Type == "object" {
				_ = json.Unmarshal([]byte(a.Custom), &value)
			}
			validated, err := jsonschema.Validate(jsonschema.Schema(schema.Properties[key]), value)
			if err != nil {
				q.Question = base + "\n\nInvalid answer: " + fmt.Sprintf("%.256s", err.Error())
				continue
			}
			content[key] = validated
			break
		}
	}
	validated, err := jsonschema.Validate(jsonschema.Schema(request.Schema), content)
	if err != nil {
		return cancel
	}
	return map[string]any{"action": "accept", "content": validated}
}

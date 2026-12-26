package activity

import (
	"fmt"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/engine/harness"
)

// Message is a line of a native session's own activity for the transcript, which Notice draws.
func Message(customType, text string) *harness.CustomMessage {
	return &harness.CustomMessage{Role: "custom", CustomType: customType, Content: text, Display: true, Timestamp: time.Now().UnixMilli()}
}

// Notice renders native activity as one dim line, like Orb's own status notes.
func Notice(message extensions.CustomMessage, _ extensions.MessageRenderOptions, theme extensions.Theme) extensions.Component {
	return notice{strings.Join(strings.Fields(fmt.Sprint(message.Content)), " "), theme}
}

type notice struct {
	text  string
	theme extensions.Theme
}

func (n notice) Render(width int) []string {
	text := []rune(n.text)
	if budget := width - 3; budget > 1 && len(text) > budget {
		text = append(text[:budget-1], '…')
	}
	return []string{"", "   " + n.theme.FG("dim", string(text))}
}

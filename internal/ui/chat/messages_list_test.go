package chat

import (
	"strings"
	"testing"
	"time"

	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ayn2op/discordo/internal/config"
	"github.com/ayn2op/tview"
	"github.com/gdamore/tcell/v3"
)

func renderPlain(ml *messagesList, message discord.Message) string {
	var sb strings.Builder
	for _, line := range ml.renderMessage(message, tcell.StyleDefault) {
		for _, segment := range line {
			sb.WriteString(segment.Text)
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

// Timestamps render in time.Local, so pin it for reproducible fixtures.
func fixedTimestamp(t *testing.T) discord.Timestamp {
	t.Helper()

	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })
	return discord.NewTimestamp(time.Date(2026, time.August, 24, 23, 2, 0, 0, time.UTC))
}

func testMessagesList(t *testing.T, boxed bool) *messagesList {
	t.Helper()

	cfg, err := config.Load("")
	if err != nil {
		t.Fatal(err)
	}
	// Keep the fixtures independent of markdown rendering and gateway state.
	cfg.Markdown.Enabled = false
	cfg.HideBlockedUsers = false
	cfg.Theme.MessagesList.AuthorBox.Enabled = boxed

	ml := newMessagesList(cfg, &Model{})
	ml.SetRect(0, 0, 40, 20)
	return ml
}

func TestWriteMessageAuthorBox(t *testing.T) {
	ml := testMessagesList(t, true)
	message := discord.Message{Author: discord.User{Username: "kai"}, Content: "XXX", Timestamp: fixedTimestamp(t)}

	want := "╭─────╮\n" +
		"│ kai │ XXX\n" +
		"╰─────╯\n" +
		"11:02PM\n"
	if got := renderPlain(ml, message); got != want {
		t.Errorf("boxed layout:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// A body taller than the gutter continues in the same column.
func TestWriteMessageAuthorBoxOverflow(t *testing.T) {
	ml := testMessagesList(t, true)
	message := discord.Message{
		Author:    discord.User{Username: "kai"},
		Content:   "the quick brown fox jumps over the lazy dog and then keeps on going",
		Timestamp: fixedTimestamp(t),
	}

	want := "╭─────╮\n" +
		"│ kai │ the quick brown fox jumps\n" +
		"╰─────╯ over the lazy dog and then\n" +
		"11:02PM keeps on going\n"
	if got := renderPlain(ml, message); got != want {
		t.Errorf("boxed overflow:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestWriteMessageInlineUnchanged(t *testing.T) {
	ml := testMessagesList(t, false)
	message := discord.Message{Author: discord.User{Username: "kai"}, Content: "XXX", Timestamp: fixedTimestamp(t)}

	want := "11:02PM kai XXX\n"
	if got := renderPlain(ml, message); got != want {
		t.Errorf("inline layout:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestWrapStyledLineWords(t *testing.T) {
	style := tcell.StyleDefault
	for _, tt := range []struct {
		name  string
		text  string
		width int
		want  []string
	}{
		{"fits", "hello", 10, []string{"hello"}},
		{"breaks on space", "hello world", 8, []string{"hello", "world"}},
		{"long word hard-breaks", "supercalifragilistic", 8, []string{"supercal", "ifragili", "stic"}},
		{"fits exactly", "ab cd", 5, []string{"ab cd"}},
		{"trailing space trimmed", "hello world ", 20, []string{"hello world"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lines := wrapStyledLineWords(tview.Line{tview.NewSegment(tt.text, style)}, tt.width)
			var got []string
			for _, line := range lines {
				var sb strings.Builder
				for _, segment := range line {
					sb.WriteString(segment.Text)
				}
				got = append(got, sb.String())
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("line %d: got %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func plain(lines []tview.Line) string {
	var sb strings.Builder
	for _, line := range lines {
		for _, segment := range line {
			sb.WriteString(segment.Text)
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

func segments(texts ...string) []tview.Line {
	lines := make([]tview.Line, 0, len(texts))
	for _, text := range texts {
		lines = append(lines, tview.Line{tview.NewSegment(text, tcell.StyleDefault)})
	}
	return lines
}

func TestComposeBoxedLines(t *testing.T) {
	gutter := segments("╭─────╮", "│ kai │", "╰─────╯", "11:02PM")
	body := segments("hello there", "second line")

	t.Run("left", func(t *testing.T) {
		want := "╭─────╮\n" +
			"│ kai │ hello there\n" +
			"╰─────╯ second line\n" +
			"11:02PM\n"
		if got := plain(composeBoxedLines(gutter, body, 0, 8, 1, tcell.StyleDefault)); got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	// Mirrored: gutter pinned to the right edge, body block flush against it
	// with a straight left edge. innerWidth 30 => gutterLeft 23, bodyLeft 11.
	t.Run("right", func(t *testing.T) {
		want := "                       ╭─────╮\n" +
			"           hello there │ kai │\n" +
			"           second line ╰─────╯\n" +
			"                       11:02PM\n"
		if got := plain(composeBoxedLines(gutter, body, 23, 11, 1, tcell.StyleDefault)); got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	})
}

// A resize must drop the cached render, whose wrapping and alignment were
// computed against the old width. A stale line wider than the list gets
// re-wrapped by the text view back to column 0, breaking the gutter.
func TestBuildItemRewrapsOnResize(t *testing.T) {
	ml := testMessagesList(t, true)
	message := discord.Message{
		ID:        1,
		Author:    discord.User{Username: "kai"},
		Content:   "the quick brown fox jumps over the lazy dog",
		Timestamp: fixedTimestamp(t),
	}

	ml.SetRect(0, 0, 52, 20)
	ml.setMessages([]discord.Message{message})
	// Row 0 is the date separator; row 1 is the message.
	if ml.buildItem(1) == nil {
		t.Fatal("no message item at row 1")
	}

	ml.SetRect(0, 0, 30, 20)
	item, ok := ml.buildItem(1).(*tview.TextView)
	if !ok {
		t.Fatal("row 1 is not a message item")
	}

	_, _, inner, _ := ml.InnerRect()
	for i, line := range item.Lines() {
		if got := lineWidth(line); got > inner {
			t.Errorf("line %d is %d wide, exceeds inner width %d: %q", i, got, inner, plain([]tview.Line{line}))
		}
	}
}

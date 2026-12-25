package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"
)

// Option is one choice of a Select.
type Option struct {
	Label string // what is shown
	Value string // what Select returns
	Note  string // shown in grey after the label
}

// ErrCancelled is what a prompt returns when the person gives up (Ctrl-C).
var ErrCancelled = errors.New("cancelled; nothing was changed")

// Prompter asks questions. The commands only ask when they have a terminal;
// every question has a flag that answers it.
type Prompter interface {
	// Confirm asks a yes/no question.
	Confirm(ctx context.Context, question string, def bool) (bool, error)
	// Select asks for one of options; def is the Value chosen on Enter.
	Select(ctx context.Context, title string, options []Option, def string) (string, error)
	// SelectWithDescription is Select with a grey line under the question
	// that describes the highlighted option: desc receives the option's
	// Value. The line prompter prints it after the answer.
	SelectWithDescription(ctx context.Context, title string, options []Option, def string, desc func(value string) string) (string, error)
	// Pick asks for one of a few short options, shown on one line.
	Pick(ctx context.Context, title string, options []Option, def string) (string, error)
	// Input asks for a line of text; def is what Enter takes. A validate that
	// returns an error asks again.
	Input(ctx context.Context, title, def string, validate func(string) error) (string, error)
	// Secret asks for a line that isn't shown as it is typed, such as a key.
	// A validate that returns an error asks again.
	Secret(ctx context.Context, title string, validate func(string) error) (string, error)
}

// NewPrompter returns the arrow-key prompter when in and out are a real
// terminal that can draw it, and the line prompter otherwise.
func NewPrompter(in io.Reader, out io.Writer, getenv func(string) string) Prompter {
	fin, inOK := in.(*os.File)
	fout, outOK := out.(*os.File)
	if inOK && outOK && term.IsTerminal(int(fin.Fd())) && term.IsTerminal(int(fout.Fd())) && getenv("TERM") != "dumb" {
		return &huhPrompter{in: in, out: out, colour: colourLevel(getenv) != NoColour}
	}
	return NewLinePrompter(in, out)
}

// huhPrompter uses charmbracelet/huh: arrow keys, one accent colour.
type huhPrompter struct {
	in     io.Reader
	out    io.Writer
	colour bool
}

func (p *huhPrompter) theme() *huh.Theme {
	t := huh.ThemeBase()
	if !p.colour {
		return t
	}
	accent := lipgloss.Color(AccentHex)
	for _, f := range []*huh.FieldStyles{&t.Focused, &t.Blurred} {
		f.Title = f.Title.Foreground(accent).Bold(true)
		f.Description = f.Description.Faint(true) // the grey of UI.Dim
		f.SelectSelector = f.SelectSelector.Foreground(accent)
		f.SelectedOption = f.SelectedOption.Foreground(accent)
		f.TextInput.Cursor = f.TextInput.Cursor.Foreground(accent)
		f.TextInput.Prompt = f.TextInput.Prompt.Foreground(accent)
		f.FocusedButton = f.FocusedButton.Background(accent)
	}
	return t
}

// label is an option's label with its note in the grey of UI.Dim.
func (p *huhPrompter) label(o Option) string {
	if o.Note == "" {
		return o.Label
	}
	if !p.colour {
		return o.Label + "  " + o.Note
	}
	return o.Label + "  " + dimCode + o.Note + reset
}

func (p *huhPrompter) run(ctx context.Context, f huh.Field) error {
	err := huh.NewForm(huh.NewGroup(f)).WithTheme(p.theme()).WithInput(p.in).WithOutput(p.out).RunWithContext(ctx)
	if errors.Is(err, huh.ErrUserAborted) {
		return ErrCancelled
	}
	return err
}

func (p *huhPrompter) Confirm(ctx context.Context, question string, def bool) (bool, error) {
	v := def
	err := p.run(ctx, huh.NewConfirm().Title(question).Affirmative("Yes").Negative("No").Value(&v))
	return v, err
}

func (p *huhPrompter) Select(ctx context.Context, title string, options []Option, def string) (string, error) {
	return p.SelectWithDescription(ctx, title, options, def, nil)
}

func (p *huhPrompter) SelectWithDescription(ctx context.Context, title string, options []Option, def string, desc func(value string) string) (string, error) {
	opts := make([]huh.Option[string], len(options))
	for i, o := range options {
		opts[i] = huh.NewOption(p.label(o), o.Value)
	}
	v := def
	sel := huh.NewSelect[string]().Title(title).Options(opts...).Value(&v)
	if desc != nil {
		sel = sel.DescriptionFunc(func() string { return desc(v) }, &v)
	}
	err := p.run(ctx, sel)
	return v, err
}

func (p *huhPrompter) Pick(ctx context.Context, title string, options []Option, def string) (string, error) {
	opts := make([]huh.Option[string], len(options))
	for i, o := range options {
		opts[i] = huh.NewOption(p.label(o), o.Value)
	}
	v := def
	err := p.run(ctx, huh.NewSelect[string]().Title(title).Options(opts...).Inline(true).Value(&v))
	return v, err
}

func (p *huhPrompter) Input(ctx context.Context, title, def string, validate func(string) error) (string, error) {
	v := def
	in := huh.NewInput().Title(title).Value(&v)
	if validate != nil {
		in = in.Validate(validate)
	}
	err := p.run(ctx, in)
	return v, err
}

func (p *huhPrompter) Secret(ctx context.Context, title string, validate func(string) error) (string, error) {
	var v string
	in := huh.NewInput().Title(title).EchoMode(huh.EchoModePassword).Value(&v)
	if validate != nil {
		in = in.Validate(validate)
	}
	err := p.run(ctx, in)
	return strings.TrimSpace(v), err
}

// linePrompter asks with plain lines: for a terminal that can't draw the
// arrow-key prompts, and for tests.
type linePrompter struct {
	in  io.Reader
	out io.Writer
}

// NewLinePrompter asks in plain text on out and reads the answers from in.
// It reads no further than each answer's end, so that the next prompter on
// the same input gets the next answer.
func NewLinePrompter(in io.Reader, out io.Writer) Prompter {
	return &linePrompter{in: in, out: out}
}

func (p *linePrompter) line() (string, error) {
	var b strings.Builder
	one := make([]byte, 1)
	for {
		n, err := p.in.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				return strings.TrimSpace(b.String()), nil
			}
			b.WriteByte(one[0])
		}
		if errors.Is(err, io.EOF) {
			if b.Len() == 0 {
				return "", ErrCancelled // the input ended
			}
			return strings.TrimSpace(b.String()), nil
		}
		if err != nil {
			return "", fmt.Errorf("read the answer: %w", err)
		}
	}
}

func (p *linePrompter) Confirm(_ context.Context, question string, def bool) (bool, error) {
	hint := "[y/N]"
	if def {
		hint = "[Y/n]"
	}
	fmt.Fprintf(p.out, "%s %s ", question, hint)
	answer, err := p.line()
	if errors.Is(err, ErrCancelled) {
		return false, nil // the input ended: that is a no, whatever the default
	}
	if err != nil {
		return false, err
	}
	switch strings.ToLower(answer) {
	case "":
		return def, nil
	case "y", "yes":
		return true, nil
	}
	return false, nil
}

func (p *linePrompter) Select(_ context.Context, title string, options []Option, def string) (string, error) {
	for {
		fmt.Fprintln(p.out, title)
		defN := 0
		for i, o := range options {
			mark := " "
			if o.Value == def {
				mark, defN = "*", i+1
			}
			label := o.Label
			if o.Note != "" {
				label += "  " + o.Note
			}
			fmt.Fprintf(p.out, " %s %d. %s\n", mark, i+1, label)
		}
		fmt.Fprintf(p.out, "Number [%d]: ", defN)
		answer, err := p.line()
		if err != nil {
			return "", err
		}
		if answer == "" && defN > 0 {
			return def, nil
		}
		if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(options) {
			return options[n-1].Value, nil
		}
		fmt.Fprintf(p.out, "Type a number from 1 to %d.\n", len(options))
	}
}

func (p *linePrompter) SelectWithDescription(ctx context.Context, title string, options []Option, def string, desc func(value string) string) (string, error) {
	v, err := p.Select(ctx, title, options, def)
	if err == nil && desc != nil {
		if d := desc(v); d != "" {
			fmt.Fprintln(p.out, d)
		}
	}
	return v, err
}

func (p *linePrompter) Pick(ctx context.Context, title string, options []Option, def string) (string, error) {
	return p.Select(ctx, title, options, def)
}

func (p *linePrompter) Input(_ context.Context, title, def string, validate func(string) error) (string, error) {
	for {
		if def != "" {
			fmt.Fprintf(p.out, "%s [%s]: ", title, def)
		} else {
			fmt.Fprintf(p.out, "%s: ", title)
		}
		answer, err := p.line()
		if err != nil {
			return "", err
		}
		if answer == "" {
			answer = def
		}
		if validate != nil {
			if err := validate(answer); err != nil {
				fmt.Fprintln(p.out, err)
				continue
			}
		}
		return answer, nil
	}
}

func (p *linePrompter) Secret(_ context.Context, title string, validate func(string) error) (string, error) {
	for {
		fmt.Fprintf(p.out, "%s: ", title)
		var answer string
		if f, ok := p.in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
			b, err := term.ReadPassword(int(f.Fd()))
			fmt.Fprintln(p.out)
			if err != nil {
				return "", fmt.Errorf("read: %w", err)
			}
			answer = strings.TrimSpace(string(b))
		} else {
			var err error
			if answer, err = p.line(); err != nil {
				return "", err
			}
		}
		if validate != nil {
			if err := validate(answer); err != nil {
				fmt.Fprintln(p.out, err)
				continue
			}
		}
		return answer, nil
	}
}

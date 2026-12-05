package telegrambot

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Command is a bot command, such as /start. Telegram shows the commands'
// names and descriptions in the bot's menu after telegram:commands.
//
// A command may also have these methods:
//
//	Aliases() []string // other names that run it, such as "begin"
//	Pattern() string   // its arguments, such as "{name} {age: \d+}"
//	Hidden() bool      // leave it out of /help and the menu
type Command interface {
	// Name is the command without the slash: lower case letters, digits
	// and underscores, up to 32 of them.
	Name() string
	// Description is what /help and the menu show next to the command.
	Description() string
	// Handle runs the command. c.Args holds the arguments.
	Handle(c *Context) error
}

// FuncCommand is a command made of a function by [NewCommand].
type FuncCommand struct {
	name, description, pattern string
	aliases                    []string
	hidden                     bool
	handle                     HandlerFunc
}

// NewCommand returns a command that runs handle:
//
//	telegrambot.NewCommand("start", "Start using the bot", func(c *telegrambot.Context) error {
//		_, err := c.Reply("Welcome!")
//		return err
//	})
func NewCommand(name, description string, handle HandlerFunc) *FuncCommand {
	return &FuncCommand{name: name, description: description, handle: handle}
}

// WithAliases returns a copy of c that other names run too.
func (c FuncCommand) WithAliases(aliases ...string) *FuncCommand {
	c.aliases = aliases

	return &c
}

// WithPattern returns a copy of c with arguments, such as
// "{name} {age: \d+}". See [Context.Args].
func (c FuncCommand) WithPattern(pattern string) *FuncCommand {
	c.pattern = pattern

	return &c
}

// Hide returns a copy of c that /help and the menu leave out.
func (c FuncCommand) Hide() *FuncCommand {
	c.hidden = true

	return &c
}

func (c *FuncCommand) Name() string        { return c.name }
func (c *FuncCommand) Description() string { return c.description }
func (c *FuncCommand) Aliases() []string   { return c.aliases }
func (c *FuncCommand) Pattern() string     { return c.pattern }
func (c *FuncCommand) Hidden() bool        { return c.hidden }

// Handle runs the command's function.
func (c *FuncCommand) Handle(ctx *Context) error {
	if c.handle == nil {
		return nil
	}

	return c.handle(ctx)
}

// registered is a command as a bot runs it.
type registered struct {
	Command
	aliases []string
	hidden  bool
	args    *regexp.Regexp
	names   []string
}

// commandSet is a bot's commands, in the order /help lists them.
type commandSet struct {
	list   []*registered
	byName map[string]*registered
	help   *registered
}

var commandNamePattern = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)

// newCommandSet checks and indexes a bot's commands. The bot's own commands
// replace shared ones with the same name.
func newCommandSet(bot *Bot, shared, own []Command, withHelp bool) (_ *commandSet, err error) {
	set := &commandSet{byName: map[string]*registered{}}
	where := "the " + bot.name + " bot"
	// A nil pointer in an interface isn't nil, and its methods may panic.
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("telegram: %s: a command panicked while it was registered, is it a nil pointer? %v", where, value)
		}
	}()

	var all []Command
	for _, list := range [][]Command{shared, own} {
		seen := map[string]bool{}
		for _, command := range list {
			if command == nil {
				return nil, fmt.Errorf("telegram: %s has a nil command", where)
			}
			name := command.Name()
			if seen[name] {
				return nil, fmt.Errorf("telegram: %s has two /%s commands", where, name)
			}
			seen[name] = true
			if i := slices.IndexFunc(all, func(c Command) bool { return c.Name() == name }); i >= 0 {
				all[i] = command
				continue
			}
			all = append(all, command)
		}
	}
	if withHelp && !slices.ContainsFunc(all, func(c Command) bool { return c.Name() == "help" }) {
		all = append(all, &helpCommand{})
	}

	for _, command := range all {
		r, err := register(command)
		if err != nil {
			return nil, fmt.Errorf("telegram: %s: %w", where, err)
		}
		for _, name := range r.names {
			if other, ok := set.byName[name]; ok {
				return nil, fmt.Errorf("telegram: %s: /%s names both the %s and the %s command", where, name, other.Name(), r.Name())
			}
			set.byName[name] = r
		}
		set.list = append(set.list, r)
		if r.Name() == "help" {
			set.help = r
		}
	}

	return set, nil
}

func register(command Command) (*registered, error) {
	r := &registered{Command: command, names: []string{command.Name()}}
	if aliased, ok := command.(interface{ Aliases() []string }); ok {
		r.aliases = aliased.Aliases()
		r.names = append(r.names, r.aliases...)
	}
	for _, name := range r.names {
		if !commandNamePattern.MatchString(name) {
			return nil, fmt.Errorf("the command name %q may hold only 1 to 32 lower case letters, digits and underscores", name)
		}
	}
	if hidden, ok := command.(interface{ Hidden() bool }); ok {
		r.hidden = hidden.Hidden()
	}
	if !r.hidden && (command.Description() == "" || len([]rune(command.Description())) > 256) {
		return nil, fmt.Errorf("the /%s command needs a description of 1 to 256 characters for the menu, or a Hidden method", command.Name())
	}
	if patterned, ok := command.(interface{ Pattern() string }); ok && patterned.Pattern() != "" {
		args, err := compilePattern(patterned.Pattern())
		if err != nil {
			return nil, fmt.Errorf("the pattern of the /%s command: %w", command.Name(), err)
		}
		r.args = args
	}

	return r, nil
}

var argNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// compilePattern turns a pattern such as "{name} {age: \d+}" into a regular
// expression that matches the arguments in order. Each argument is a word
// unless the pattern gives its own expression, and a missing argument leaves
// those after it missing too. An argument ends at a space or the end of the
// text, so "{mode: on|off}" doesn't take "on" from "onward", and the
// expression ignores case, as the PHP SDK's does.
func compilePattern(pattern string) (*regexp.Regexp, error) {
	type arg struct{ name, expr string }
	var args []arg
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case ' ', '\t', '\n':
			continue
		case '{':
		default:
			return nil, fmt.Errorf("%q has text outside {placeholders}", pattern)
		}

		depth, end := 0, -1
		for j := i; j < len(pattern) && end < 0; j++ {
			switch pattern[j] {
			case '{':
				depth++
			case '}':
				if depth--; depth == 0 {
					end = j
				}
			}
		}
		if end < 0 {
			return nil, fmt.Errorf("%q has an unclosed {", pattern)
		}

		name, expr, _ := strings.Cut(pattern[i+1:end], ":")
		name, expr = strings.TrimSpace(name), strings.TrimSpace(expr)
		if !argNamePattern.MatchString(name) {
			return nil, fmt.Errorf("%q isn't an argument name", name)
		}
		if slices.ContainsFunc(args, func(a arg) bool { return a.name == name }) {
			return nil, fmt.Errorf("the argument %q appears twice", name)
		}
		if _, err := regexp.Compile(expr); err != nil {
			return nil, err
		}
		args = append(args, arg{name: name, expr: cmp.Or(expr, `\S+`)})
		i = end
	}
	if len(args) == 0 {
		return nil, fmt.Errorf("%q has no {placeholders}", pattern)
	}

	expr := ""
	for i := len(args) - 1; i >= 0; i-- {
		expr = `(?:(?P<` + args[i].name + `>(?:` + args[i].expr + `))(?:\s+|$)` + expr + `)?`
	}

	return regexp.Compile(`(?i)^\s*` + expr)
}

// arguments returns the named arguments in text.
func (r *registered) arguments(text string) map[string]string {
	args := map[string]string{}
	if r.args == nil {
		return args
	}
	match := r.args.FindStringSubmatch(text)
	for i, name := range r.args.SubexpNames() {
		if name != "" && i < len(match) && match[i] != "" {
			args[name] = match[i]
		}
	}

	return args
}

// invocation is a command in a message.
type invocation struct {
	name      string
	mention   string
	mentioned bool
	arguments string
}

// invocations returns the commands in a message's text or caption, each with
// the text up to the next command as its arguments.
func invocations(m *Message) []invocation {
	if m == nil {
		return nil
	}
	text, entities := m.Text, m.Entities
	if text == "" {
		text, entities = m.Caption, m.CaptionEntities
	}
	units := encode16(text)

	var commands []MessageEntity
	for _, entity := range entities {
		if entity.Type == "bot_command" {
			commands = append(commands, entity)
		}
	}
	slices.SortStableFunc(commands, func(a, b MessageEntity) int { return cmp.Compare(a.Offset, b.Offset) })

	var found []invocation
	for i, entity := range commands {
		end := entity.Offset + entity.Length
		token, ok := slice16(units, entity.Offset, end)
		if !ok || !strings.HasPrefix(token, "/") {
			continue
		}
		next := len(units)
		if i+1 < len(commands) {
			next = max(end, commands[i+1].Offset)
		}
		arguments, _ := slice16(units, end, min(next, len(units)))
		name, mention, mentioned := strings.Cut(token[1:], "@")
		found = append(found, invocation{
			name:      strings.ToLower(name),
			mention:   mention,
			mentioned: mentioned,
			arguments: strings.TrimSpace(arguments),
		})
	}

	return found
}

// helpCommand is the generated /help command, which lists the others.
type helpCommand struct{}

func (helpCommand) Name() string        { return "help" }
func (helpCommand) Description() string { return "Get a list of available commands" }
func (helpCommand) Aliases() []string   { return []string{"listcommands"} }

func (helpCommand) Handle(c *Context) error {
	var text strings.Builder
	for _, command := range c.Bot.commands.list {
		if !command.hidden {
			fmt.Fprintf(&text, "/%s - %s\n", command.Name(), command.Description())
		}
	}

	_, err := c.Reply(text.String())

	return err
}

// Commands returns the bot's commands, the generated /help among them, in
// the order /help lists them.
func (b *Bot) Commands() []Command {
	if b.commands == nil {
		return nil
	}
	commands := make([]Command, len(b.commands.list))
	for i, command := range b.commands.list {
		commands[i] = command.Command
	}

	return commands
}

// MenuCommands returns the commands that telegram:commands puts in the
// bot's menu: every command but the hidden ones.
func (b *Bot) MenuCommands() []BotCommand {
	var menu []BotCommand
	if b.commands == nil {
		return menu
	}
	for _, command := range b.commands.list {
		if !command.hidden {
			menu = append(menu, BotCommand{Command: command.Name(), Description: command.Description()})
		}
	}

	return menu
}

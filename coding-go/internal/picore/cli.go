package picore

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"golang.org/x/term"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const help = "media-code prepare --cwd DIR (inspect a Go module, see prepare --help)\nmedia-code [chat] [-c | -r ID] [--live] [--key-file DPAPI_PATH] [--trial TASK] [-p prompt] [--home PRIVATE_DIRECTORY] [--demo]\nWithout --live the console is offline. /help lists local tools."
const commands = `/name TITLE   /search TEXT   /tree [ID]   /fork [USER_ID]   /clone   /copy (clipboard in terminal)
/login [deepseek|github]   /logout [deepseek|github]   /share   /bug DESCRIPTION
/export NAME.html or [--tree] NAME.jsonl   /import NAME.jsonl   /compact [focus]
/trust [on|off]   /resources   /reload   /skills   /templates   /expand PROMPT
/model [ID]  /scoped-models [ID,ID]   /thinking [off|low|high|max]   /settings   /theme   /hotkeys   /changelog
/steering MODE  /follow-up MODE   /auto-compact on|off   /auto-retry on|off
/ls [PATH]   /grep REGEX   /find GLOB
/files  /read FILE  /bash grep TEXT  /bash git diff  /scope
/write FILE :: CONTENT     /edit FILE :: OLD :: NEW   (read first)
/diff   /select 1 3   /test   /checks   /apply or 应用   /rollback   /recovery
/bash ls DIR   /bash git status   /bash go test ./pkg -run TestName   /bash gofmt -w PATH [&& go test ./...]
/history   /session   /network   /new   /resume [ID]   /continue (live, new consent)   /quit
Esc cancels running work. Enter steers. Alt+Enter queues a follow-up under the same permissions and request allowance.
Offline by default. Start with --live to ask DeepSeek. Local changes stay in the copy until reviewed.`

func IsCommand(args []string) bool {
	if len(args) == 0 {
		return term.IsTerminal(int(os.Stdin.Fd()))
	}
	switch args[0] {
	case "--independent-review", "--indexed", "--ssh-runner", "--agent-dir", "--cwd", "--session-id", "--tui-mode", "--offline", "--no-themes", "--prompt-template", "--skill", "--theme", "--use-theme", "--no-builtin-tools", "--verbose", "--version", "-v", "--no-session", "--stdin", "--provider", "--export", "--fork", "--models", "--system-prompt", "--append-system-prompt", "--no-extensions", "--no-skills", "--no-context-files", "--no-prompt-templates", "--images", "--plain", "--tools", "-t", "--no-tools", "-nt", "--mode", "--rpc-commands", "--list-models", "--allow", "--model", "--session-dir", "--name", "--session", "--thinking", "chat", "--requests", "--stream", "--max-output", "--require-new-tests", "--rehearse", "--trial", "--key-file", "--live", "--demo", "-c", "--continue", "-r", "--resume", "-p", "--print", "--home":
		return true
	}
	return false
}
func homePath() (string, error) {
	if home := os.Getenv("MEDIA_CODE_HOME"); home != "" {
		return home, nil
	}
	p, e := os.Executable()
	if e != nil {
		return "", e
	}
	return filepath.Join(filepath.Dir(p), ".runtime", "sessions"), nil
}
func Run(ctx context.Context, args []string) error {
	if len(args) > 0 && args[0] == "prepare" {
		return prepare(ctx, args[1:])
	}
	if len(args) > 0 && args[0] == "chat" {
		args = args[1:]
	}
	flags := flag.NewFlagSet("media-code", flag.ContinueOnError)
	images := flags.Bool("images", false, "allow explicit @PNG and @JPEG project attachments for Flash")
	plain := flags.Bool("plain", false, "use the scrolling terminal instead of the full-screen view")
	audit := flags.Bool("independent-review", false, "reserve one separate, tool-free review of a tested draft within the task limit")
	indexed := flags.Bool("indexed", false, "index file digests and load text on demand")
	sshConfig := flags.String("ssh-runner", "", "absolute path of a trusted external SSH Go runner profile")
	var opts launchOptions
	opts.flags(flags)
	var live, demo, cont, stream, rehearse bool
	flags.BoolVar(&rehearse, "rehearse", false, "exercise the offline test runner on a fixed public repair")
	var limit, outputLimit int
	var mode, allow, selectedModel, title, rpcCommands string
	var listModels, noTools bool
	var filter string
	for _, n := range []string{"t", "tools"} {
		flags.StringVar(&filter, n, "", "read,bash,edit,write,ls,grep,find")
	}
	for _, n := range []string{"nt", "no-tools", "nbt", "no-builtin-tools"} {
		flags.BoolVar(&noTools, n, false, "disable model tools")
	}
	flags.BoolVar(&listModels, "list-models", false, "list configured models")
	flags.StringVar(&selectedModel, "model", model, "deepseek-flash")
	flags.StringVar(&mode, "mode", "text", "text, json or rpc")
	flags.StringVar(&rpcCommands, "rpc-commands", "", "authorize offline RPC commands: read or test")
	flags.StringVar(&allow, "allow", "", "authorize one live JSON/RPC task: read, work or test")
	flags.StringVar(&title, "name", "", "name the session")

	var effort string
	flags.StringVar(&effort, "thinking", "high", "DeepSeek reasoning effort: off, low, high or max")
	var requireNew, requireReplay bool
	flags.BoolVar(&requireReplay, "require-regression", false, "require a new test that fails on the task baseline and passes in the full suite")
	flags.IntVar(&outputLimit, "max-output", answerMax, "lower interactive completion limit (64-384000)")
	flags.BoolVar(&requireNew, "require-new-tests", false, "require a newly declared passing Go test for permission 3")
	flags.IntVar(&limit, "requests", defaultRequests, "request allowance per task including summaries (default 32, trial 8)")
	flags.BoolVar(&stream, "stream", true, "stream interactive responses. Use --stream=false for JSON")
	var home, once, id, keyFile, trial string
	flags.StringVar(&keyFile, "key-file", "", "explicit Windows current-user DPAPI file for --live")
	flags.StringVar(&trial, "trial", "", "public example: explain, repair or feature. Preview unless --live")

	flags.BoolVar(&live, "live", false, "use a privately entered DeepSeek key after task confirmation")
	flags.BoolVar(&demo, "demo", false, "run an offline scripted example in a separate fixture")
	for _, k := range []string{"c", "continue"} {
		flags.BoolVar(&cont, k, false, "continue this project's latest interactive session")
	}
	for _, k := range []string{"r", "resume"} {
		flags.StringVar(&id, k, "", "resume a session ID")
	}
	for _, k := range []string{"p", "print"} {
		flags.StringVar(&once, k, "", "single prompt or offline slash command")
	}
	flags.StringVar(&home, "agent-dir", "", "private project configuration and session root")
	flags.StringVar(&home, "session-dir", "", "session home")
	flags.StringVar(&id, "session", "", "session ID in this project")
	flags.StringVar(&home, "home", "", "private directory outside the project")
	if e := flags.Parse(args); e != nil {
		if errors.Is(e, flag.ErrHelp) {
			return nil
		}
		return e
	}
	explicit := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	if (*indexed || *audit) && (demo || rehearse || trial != "") {
		return errors.New("indexed workspaces and independent review require a project task")
	}
	if explicit["ssh-runner"] && (*sshConfig == "" || trial != "" || demo || rehearse) {
		return errScope
	}
	if opts.offline && live || opts.tui != "fullscreen" && opts.tui != "regular" {
		return errScope
	}
	if opts.tui == "regular" {
		*plain = true
	}
	if opts.version {
		fmt.Println("media-code " + releaseVersion)
		return nil
	}
	if err := opts.validate(); err != nil {
		return err
	}
	if opts.stdin && (mode != "json" || !live || term.IsTerminal(int(os.Stdin.Fd()))) {
		return errors.New("--stdin needs piped text and an explicitly authorized live JSON task")
	}
	if opts.noSession && (cont || id != "" || opts.fork != "" || opts.export != "" || demo || trial != "" || rehearse) {
		return errScope
	}
	if opts.fork != "" || opts.export != "" {
		if opts.fork != "" && opts.export != "" || cont || id != "" || once != "" || demo || trial != "" || rehearse || mode != "text" || opts.export != "" && live {
			return errScope
		}
		id = opts.fork
		if opts.export != "" {
			id = opts.export
		}
		if !validID(id) {
			return errScope
		}
	}
	enabled, optionErr := selectTools(filter, noTools)
	if optionErr != nil || enabled != nil && (trial != "" || demo) {
		return errors.New("choose an explicit tool list or --no-tools for a regular session")
	}
	if listModels {
		fmt.Println("deepseek/" + model + "\ndeepseek/" + proModel)
		return nil
	}
	selectedModel = strings.TrimPrefix(selectedModel, "deepseek/")
	if !supports(selectedModel) || trial != "" && selectedModel != model {
		return errors.New("unconfigured model")
	}
	if mode != "text" && mode != "rpc" && mode != "json" {
		return errors.New("unknown mode")
	}
	var initial, outputName string
	if opts.export != "" {
		if flags.NArg() > 1 {
			return errScope
		}
		outputName = flags.Arg(0)
		if outputName != "" && !strings.HasSuffix(outputName, ".html") {
			return errScope
		}
	} else if flags.NArg() > 0 {
		args := strings.Join(flags.Args(), " ")
		switch {
		case mode == "rpc":
			return errScope
		case once != "":
			once += " " + args
		case mode == "json" || !live:
			once = args
		default:
			initial = args
		}
	}
	if opts.stdin {
		var err error
		once, err = opts.prompt(once, os.Stdin)
		if err != nil {
			return err
		}
	}
	machine := mode != "text"
	permission, authorized := consent(allow)
	if allow != "" && (!machine || !live) || machine && (demo || trial != "" || rehearse || mode == "rpc" && once != "" || mode == "json" && once == "" || live && (!authorized || keyFile == "")) {
		return errors.New("use --mode json PROMPT or --mode rpc. Live structured tasks require --key-file and explicit --allow read, work or test")
	}
	if rpcCommands != "" {
		if mode != "rpc" || live || rpcCommands != "read" && rpcCommands != "test" {
			return errors.New("--rpc-commands read|test is for offline RPC only")
		}
		permission, authorized = consent(rpcCommands)
	}
	if !validName(title) {
		return errScope
	}
	if cont && id != "" || once != "" && (id != "" || cont) || demo && (cont || live || id != "" || once != "") {
		return errors.New(help)
	}
	if trial != "" && !explicit["requests"] {
		limit = trialRequests
	}
	if effort != "off" && effort != "low" && effort != "high" && effort != "max" {
		return errors.New("invalid thinking level")
	}
	if (!live || trial != "") && (explicit["thinking"] || explicit["stream"]) {
		return errors.New("provider options need a live, non-trial task")
	}
	needsTest := requireNew || requireReplay
	invalidTestMode := needsTest && (machine && !permission.Commands || !machine && once != "")
	if outputLimit < 64 || outputLimit > answerMax || invalidTestMode || (needsTest || outputLimit != answerMax) && (!live || trial != "") {
		return errors.New("use --live outside trials. Test requirements need interactive mode or --allow test")
	}
	if limit < 1 || trial != "" && limit > trialRequests {
		return errors.New("invalid request limit or streaming mode")
	}
	if keyFile != "" && !live {
		return errors.New("--key-file needs --live")
	}
	if rehearse && (live || trial == "" || home == "") {
		return errors.New("rehearsal needs a test trial and --home without --live")
	}
	if trial != "" {
		if cont || once != "" || id != "" || demo {
			return errors.New("trials cannot load another workspace or session")
		}
		if rehearse {
			fn, e := rehearsal(trial)
			if e != nil {
				return e
			}
			fmt.Println("Offline scripted rehearsal. Usage counters are synthetic.")
			return performTrial(ctx, home, trial, fn, os.Stdout, limit, "rehearsal")
		}
		if !live {
			return runTrial(ctx, "", trial, nil, os.Stdout)
		}
		if keyFile == "" || home == "" {
			return errors.New("live trials require an explicit --key-file and --home")
		}
		if _, _, e := trialQuestion(trial); e != nil {
			return e
		}
		fn, e := providerFromFile(keyFile)
		if e != nil {
			return e
		}
		return performTrial(ctx, home, trial, fn, os.Stdout, limit, "live")
	}
	if cont {
		id = "latest"
	}
	if home == "" {
		var e error
		home, e = homePath()
		if e != nil {
			return e
		}
	}
	if demo {
		return Demo(ctx, home, os.Stdout)
	}
	interactive := term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stderr.Fd()))
	if live && !interactive && !machine {
		return errors.New("live mode requires an interactive terminal for private input and confirmation")
	}
	wd, e := os.Getwd()
	if e != nil {
		return e
	}
	if opts.cwd != "" {
		wd = opts.cwd
	}
	w, e := openWorkspace(wd, home)
	if e != nil {
		return e
	}
	defer w.close()
	if opts.export != "" {
		var session Session
		if err := loadState(filepath.Join(w.folder, id+".json"), &session); err != nil {
			return err
		}
		if session.ID != id || session.Project != w.dir || !session.validTree() {
			return errScope
		}
		w.Session = &session
		path, err := w.exportSession(outputName)
		if err == nil {
			fmt.Println(display(path))
		}
		return err
	}
	if *audit && (!live || trial != "" || machine && !permission.Commands) {
		return errScope
	}
	w.independent = *audit
	w.indexed = *indexed
	w.launch = opts
	w.images = *images
	w.online = live
	w.rpcShell = mode == "rpc" && authorized
	w.allowed = enabled
	w.selectedModel = selectedModel
	w.modelLocked = live && machine
	w.stream = stream
	w.effort = effort
	w.pinEffort = explicit["thinking"]
	w.requestLimit = limit
	w.requireNew = requireNew || requireReplay
	w.requireReplay = requireReplay
	w.outputLimit = outputLimit
	if e = w.launchSession(id, once != "" && !(machine && live && permission.Edit)); e != nil {
		return e
	}
	if *sshConfig != "" {
		if e = w.loadSSH(*sshConfig); e != nil {
			return e
		}
	}
	if opts.fork != "" {
		if _, err := w.navigate("/clone", "", true); err != nil {
			return err
		}
	}
	if initial != "" {
		if !interactive || userMessage(initial) != nil {
			return errScope
		}
		w.draft = initial
	}
	if live && once != "" {
		w.initialInput = once
		if once, e = w.prepareInput(once); e != nil {
			return e
		}
	}
	if title != "" {
		if _, e = w.navigate("/name", title, true); e != nil {
			return e
		}
	}
	if !live && once != "" && !machine {
		text, err := w.local(ctx, once, false)
		if err == nil {
			fmt.Println(display(text))
		}
		return err
	}
	var modelFn Provider
	if live {
		fmt.Fprintln(os.Stderr, display(w.info()))
		if keyFile == "" && !machine && once == "" {
			if _, err := os.Lstat(w.managedKey()); err == nil {
				keyFile = w.managedKey()
				w.managedLogin = true
			}
		}
		if keyFile != "" {
			modelFn, e = providerFromFile(keyFile)
			if e != nil {
				return e
			}
		} else if once != "" {
			fmt.Fprint(os.Stderr, "DeepSeek key (hidden, process only, no request yet): ")
			key, e := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
			if e != nil || len(key) < 12 || len(key) > 256 {
				clear(key)
				return errors.New("invalid key input")
			}
			modelFn = liveProvider(strings.TrimSpace(string(key)))
			clear(key)
		}
	}
	if machine {
		return wire(ctx, w, modelFn, permission, mode, once, os.Stdin, os.Stdout)
	}
	if id != "" && once == "" {
		for i := len(w.History) - 1; i >= 0; i-- {
			m := w.History[i]
			if m.Role == "user" {
				fmt.Fprintln(os.Stderr, "Last user turn:", display(short(m.Content, 240)), "· /history")
				break
			}
		}
	}
	w.plain = *plain
	return console(ctx, w, modelFn, interactive, once)
}
func (w *Workspace) info() string {
	tested := "not verified"
	if w.Tested != "" && w.Tested == w.version(w.View) {
		tested = "passed " + w.Test
		if cmd := w.pendingBuild(w.Tested); cmd != "" {
			tested += " (unresolved: " + cmd + ")"
		}
	}
	task := fmt.Sprintf("\nName %s · %d active messages · %d other entries", w.Name, len(w.History), len(w.Other))
	if w.Task != nil {
		task += fmt.Sprintf("\nLast task: %s · %d requests · %d shortened contexts", w.Task.Status, w.Task.Requests, w.Task.Compactions)
	}
	if w.Task != nil && len(w.Task.Network) > 0 {
		task += "\nLast HTTP: " + w.Task.Network[len(w.Task.Network)-1].String() + " · /network"
	}
	if w.Task != nil && w.Task.Review != nil {
		task += "\nLast model review: " + w.reviewStatus()
	}
	if w.NeedsReplay || w.requireReplay {
		task += "\nRegression replay required on the task baseline."
	} else if w.NeedsNewTest || w.requireNew {
		task += "\nNew passing regression test required for checked work."
	}
	if msg := w.Omissions.notice(); msg != "" {
		tested += " · " + msg
	}
	return fmt.Sprintf("Project %s\nSession %s · %d files · %d excluded entries · %d changed · %s\nRequests %d · input %d · output %d · unknown charges %d · pending %t", w.dir, w.ID, len(w.names()), w.skip, len(changes(w.Base, w.View)), tested, w.Requests, w.Input, w.Output, w.Unknown, w.Pending) + task
}
func (w *Workspace) scope() string {
	return w.info() + "\nBase fingerprint: " + w.version(w.Base) + "\nRunner: " + w.consentLabel() + "\n" + w.resources.list() + "\nPermitted names and text in this copy, prior chat, private reasoning history and tool results may be shared in live mode:\n" + strings.Join(w.names(), "\n")
}
func (w *Workspace) local(ctx context.Context, line string, interactive bool) (string, error) {
	if interactive && strings.HasPrefix(line, "!") {
		return w.bang(ctx, line)
	}
	name, arg, _ := strings.Cut(strings.TrimSpace(line), " ")
	arg = strings.TrimSpace(arg)
	if c, ok := w.command(name); ok {
		return w.runCommand(ctx, c, arg)
	}
	switch name {
	case "/help":
		return commands + "\n" + w.resources.list() + w.extensionHelp(), nil
	case "/steering", "/follow-up", "/auto-compact", "/auto-retry", "/trust", "/reload", "/skills", "/templates", "/settings", "/thinking", "/model", "/scoped-models", "/hotkeys", "/changelog", "/resources", "/theme":
		return w.configureCommand(name, arg, interactive)
	case "/expand":
		return w.expand(arg)
	case "/scope":
		return w.scope(), nil
	case "/history":
		var result strings.Builder
		for _, m := range w.History {
			if m.Role == "tool" {
				continue
			}
			if m.Content != "" {
				fmt.Fprintf(&result, "%s › %s\n", m.Role, m.Content)
			}
			for _, call := range m.Calls {
				fmt.Fprintf(&result, "→ %s\n", call.Function.Name)
			}
		}
		return result.String(), nil
	case "/network":
		return w.networkReport(), nil
	case "/checks":
		if len(w.Checks) == 0 {
			return "No checks recorded.", nil
		}
		var b strings.Builder
		for _, v := range w.Checks {
			fmt.Fprintf(&b, "%s %s %s %d ms\n%s\n", v.Snapshot[:min(12, len(v.Snapshot))], v.Command, v.Status, v.DurationMS, v.Summary)
			if r := v.Replay; r != nil {
				fmt.Fprintf(&b, "Original with final tests: %s %s exit %d matched=%t\n%s\n", short(r.Snapshot, 12), r.Command, r.Exit, r.Matched, r.Summary)
			}
			if v.NewTest != "" {
				fmt.Fprintln(&b, "Observed new test:", v.NewTest)
			}
		}
		return b.String(), nil
	case "/tree", "/fork", "/clone", "/name", "/export", "/import", "/copy", "/search":
		return w.navigate(name, arg, interactive)
	case "/session":
		return w.info(), nil
	case "/ls", "/find", "/grep":
		a := ToolArgs{Pattern: arg}
		if name == "/ls" {
			a.Path = arg
		}
		return w.search(ctx, name[1:], a)
	case "/files":
		return strings.Join(w.names(), "\n"), nil
	case "/new", "/resume":
		if !interactive {
			return "", errors.New("interactive sessions only")
		}
		if name == "/resume" && arg == "" {
			return w.findSessions(""), nil
		}
		if name == "/new" {
			arg = ""
		}
		if e := w.start(arg, false); e != nil {
			return "", e
		}
		return w.info(), nil
	case "/diff":
		return w.diff(nil)
	case "/select":
		var choices []int
		for _, item := range strings.Fields(arg) {
			i, e := strconv.Atoi(item)
			if e != nil {
				w.clearSelection()
				return "", e
			}
			choices = append(choices, i)
		}
		if len(choices) == 0 {
			w.clearSelection()
			return "", errors.New("select file numbers")
		}
		return w.diff(choices)
	case "应用", "应用。", "/apply":
		if !interactive || arg != "" {
			return "", errors.New("review /diff and explicitly apply in the terminal")
		}
		return w.apply()
	case "/rollback":
		if !interactive {
			return "", errors.New("rollback requires an interactive terminal")
		}
		return w.rollback(arg)
	case "/recovery":
		return w.recovery()
	case "/read":
		content, e := w.body(arg)
		if e != nil {
			return "", e
		}
		w.seen[arg] = hash([]byte(content))
		return content, nil
	case "/edit", "/write":
		if !interactive {
			return "", errors.New("use interactive mode to edit")
		}
		parts := strings.Split(arg, " :: ")
		if name == "/edit" && len(parts) != 3 || name == "/write" && len(parts) != 2 {
			return "", errors.New(commands)
		}
		old := ""
		if len(parts) == 3 {
			old = parts[1]
		}
		if protected(w.Base, parts[0]) {
			return "", errors.New("original tests and module metadata are read-only")
		}
		v, e := w.changeCopy(name[1:], parts[0], old, parts[len(parts)-1], nil)
		if e != nil {
			return "", e
		}
		w.View = v
		w.markChange(parts[0], name == "/write")
		if e = w.save(); e != nil {
			return "", e
		}
		return w.diff(nil)
	case "/test", "/bash":
		view := w.View
		if name == "/test" {
			arg = w.Test
			if arg == "" {
				arg = "go test ./..."
			}
			if w.matching() {
				view = w.selected
			}
		}
		if strings.HasPrefix(arg, "gofmt -w ") {
			if !interactive {
				return "", errScope
			}
			defer w.endCommands()
			result, e := w.formatAndCheck(ctx, arg, Permit{Edit: true, Commands: true})
			return result, errors.Join(e, w.save())
		}
		if !isRun(arg) {
			if isDiff(arg) {
				return w.inspectDiff(arg)
			}
			return w.shell(ctx, view, arg)
		}
		if !interactive {
			return "", errors.New("run tests in an interactive session")
		}
		defer w.endCommands()
		result, e := w.check(ctx, view, arg)
		if se := w.save(); se != nil {
			return "", se
		}
		return result, e
	}
	return "", errors.New("offline. Use /help or restart with --live for natural language")
}
func Demo(ctx context.Context, home string, out io.Writer) error {
	if e := os.MkdirAll(home, 0700); e != nil {
		return e
	}
	tmp, e := os.MkdirTemp(home, "demo-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(tmp)
	d := filepath.Join(tmp, "source")
	if e = os.Mkdir(d, 0700); e != nil {
		return e
	}
	f := filepath.Join(d, "README.md")
	if e = os.WriteFile(f, []byte("Time: 1 second"), 0600); e != nil {
		return e
	}
	w, e := openWorkspace(d, filepath.Join(tmp, "state"))
	if e != nil {
		return e
	}
	defer w.close()
	if e = w.start("", false); e != nil {
		return e
	}
	seq := []Function{
		{"bash", "{\"command\":\"ls\"}"},
		{"read", "{\"path\":\"README.md\"}"},
		{"edit", "{\"path\":\"README.md\",\"oldText\":\"1 second\",\"newText\":\"1.750 seconds\"}"},
		{"write", "{\"path\":\"docs/example.md\",\"content\":\"1.750 seconds\"}"},
		{"bash", "{\"command\":\"grep 1.750\"}"},
	}
	i := 0
	next := func(context.Context, []byte, func(string)) (answer, error) {
		a := answer{Message: Message{Role: "assistant"}, Input: 1, Output: 1}
		if i == len(seq) {
			a.Message.Content = "Done"
		} else {
			a.Message.Calls = []Call{{fmt.Sprint(i), "function", seq[i]}}
			i++
		}
		return a, nil
	}
	fmt.Fprintln(out, "Offline scripted demo. No model or project tests.")
	t := turn{w, Permit{Edit: true}, next, func(s string) { fmt.Fprint(out, s) }, nil}
	if e = t.run(ctx, "Preserve milliseconds in the docs."); e != nil {
		return e
	}
	if e = w.start(w.ID, false); e != nil {
		return e
	}
	diff, e := w.diff(nil)
	if e != nil {
		return e
	}
	b, e := os.ReadFile(f)
	if e != nil || string(b) != "Time: 1 second" || w.View["docs/example.md"] != "1.750 seconds" || w.View["README.md"] != "Time: 1.750 seconds" {
		return errors.New("demo failed")
	}
	fmt.Fprintln(out, diff, "Verified: 2 changes, resumed, original unchanged.")
	return nil
}

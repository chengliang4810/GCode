package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

// RunToolOptions contains process-local settings owned by the execution host.
type RunToolOptions struct {
	Shell         ShellRuntime
	Env           map[string]string
	EnvFile       string
	OpenOutput    func(context.Context) (io.WriteCloser, string, error)
	TaskStarted   func(string)
	TaskCompleted func(contracts.BackgroundTask, model.ToolOutput)
}

const (
	maxActiveBackgroundTasks    = 64
	maxCompletedBackgroundTasks = 64
)

type BackgroundTasks struct {
	versions      fileVersions
	closeOnce     sync.Once
	shell         ShellRuntime
	snapshot      bashSnapshot
	ctx           context.Context
	cancel        context.CancelFunc
	env           map[string]string
	openOutput    func(context.Context) (io.WriteCloser, string, error)
	taskStarted   func(string)
	taskCompleted func(contracts.BackgroundTask, model.ToolOutput)
	mu            sync.Mutex
	closed        bool
	tasks         map[string]*backgroundTask
	active        int
	completed     []string
	wg            sync.WaitGroup
}

type backgroundTask struct {
	id, command, description string
	cancel                   context.CancelFunc
	done, announced          chan struct{}
	output, stdout, stderr   boundedOutput
	mu                       sync.Mutex
	status                   string
	exitCode                 int
	stalled                  atomic.Bool
	startedAt, finishedAt    time.Time
	err                      error
}

func NewToolSet(ctx context.Context, options RunToolOptions) ([]Tool, *BackgroundTasks) {
	if options.Shell.Name == "" {
		options.Shell = DetectShell()
	}
	ownerCtx, cancel := context.WithCancel(ctx)
	owner := &BackgroundTasks{shell: options.Shell, ctx: ownerCtx, cancel: cancel, env: make(map[string]string, len(options.Env)),
		tasks: map[string]*backgroundTask{}, openOutput: options.OpenOutput, taskStarted: options.TaskStarted, taskCompleted: options.TaskCompleted}
	for key, value := range options.Env {
		if !strings.EqualFold(key, "GCODE_SESSION_ENV_FILE") && !strings.EqualFold(key, "GCODE_BASH_SNAPSHOT") {
			owner.env[key] = value
		}
	}
	return owner.Tools(options.EnvFile), owner
}

func (r *BackgroundTasks) Close() {
	r.closeOnce.Do(func() {
		r.mu.Lock()
		r.closed = true
		r.cancel()
		r.mu.Unlock()
		r.wg.Wait()
		r.snapshot.close()
	})
}

func (r *BackgroundTasks) Tools(envFile string) []Tool {
	env := maps.Clone(r.env)
	if r.shell.Name == "bash" && envFile != "" {
		env["GCODE_SESSION_ENV_FILE"] = envFile
	}
	return []Tool{
		readTool{versions: &r.versions, openOutput: r.openOutput}, writeTool{&r.versions}, editTool{&r.versions},
		searchTool{name: "grep", openOutput: r.openOutput}, searchTool{name: "glob", openOutput: r.openOutput},
		shellTool{owner: r, env: env},
		webSearchTool{endpoint: webSearchEndpoint}, webFetchTool{},
		bashOutputTool{r}, killShellTool{r},
	}
}

func (r *BackgroundTasks) List() []contracts.BackgroundTask {
	r.mu.Lock()
	defer r.mu.Unlock()
	tasks := make([]contracts.BackgroundTask, 0, len(r.tasks))
	for _, task := range r.tasks {
		tasks = append(tasks, task.detail())
	}
	slices.SortFunc(tasks, func(a, b contracts.BackgroundTask) int { return strings.Compare(a.ID, b.ID) })
	return tasks
}

// Inspect does not copy stdout or stderr, wait for the process, or claim its result.
func (r *BackgroundTasks) Inspect(id string) (contracts.BackgroundTask, time.Time, error) {
	task, err := r.find(id)
	if err != nil {
		return contracts.BackgroundTask{}, time.Time{}, err
	}
	detail := task.detail()
	task.output.preview.Lock()
	defer task.output.preview.Unlock()
	return detail, task.output.lastWrite, nil
}

func (task *backgroundTask) detail() contracts.BackgroundTask {
	task.mu.Lock()
	defer task.mu.Unlock()
	detail := contracts.BackgroundTask{
		ID: task.id, Title: firstTaskTitle(task), Status: task.status, Command: task.command,
		StartedAt: task.startedAt, FinishedAt: task.finishedAt, ExitCode: task.exitCode,
	}
	if task.err != nil {
		detail.Error = task.err.Error()
	}
	return detail
}

func firstTaskTitle(task *backgroundTask) string {
	if task.description != "" {
		return task.description
	}
	return task.command
}

func (r *BackgroundTasks) Stop(id string) error {
	task, err := r.find(id)
	if err == nil {
		task.cancel()
	}
	return err
}

type shellTool struct {
	owner *BackgroundTasks
	env   map[string]string
}

func (shellTool) Concurrent() bool { return false }

func (t shellTool) Definition() model.Tool {
	fields := map[string]any{
		"command":     map[string]any{"type": "string", "minLength": 1, "description": shellInstructions(t.owner.shell.Name)},
		"description": map[string]any{"type": "string", "description": "Short task label"},
		"timeout":     map[string]any{"type": "number", "exclusiveMinimum": 0, "maximum": 600, "description": "Hard limit in seconds. If omitted, foreground jobs move to background after 60s and stop after 90s without output."},
	}
	fields["run_in_background"] = map[string]any{"type": "boolean", "description": "Return a task ID immediately."}
	return toolDefinition("shell", "Run commands in the working directory. Use run_in_background for long, quiet jobs.", fields, "command")
}

func (t shellTool) Execute(ctx context.Context, cwd string, raw json.RawMessage) (model.ToolOutput, error) {
	var args struct {
		Command     string   `json:"command"`
		Description string   `json:"description"`
		Timeout     *float64 `json:"timeout"`
		Background  bool     `json:"run_in_background"`
	}
	if err := decodeToolInput(raw, &args); err != nil {
		return model.ToolOutput{}, err
	}
	if err := ctx.Err(); err != nil {
		return model.ToolOutput{}, err
	}
	var wait time.Duration
	if args.Timeout != nil {
		wait = time.Duration(*args.Timeout * float64(time.Second))
		if wait <= 0 || wait > 600*time.Second {
			return model.ToolOutput{}, errors.New("timeout must be positive and at most 600 seconds")
		}
	}
	if err := t.owner.ctx.Err(); err != nil {
		return model.ToolOutput{}, err
	}
	if args.Background {
		task, err := t.start(ctx, cwd, args.Command, args.Description, true, wait)
		if err != nil {
			return model.ToolOutput{}, err
		}
		return t.taskStarted(task), nil
	}
	if longForegroundSleep(args.Command) {
		return model.ToolOutput{}, errors.New("foreground sleep of 25 seconds or more is blocked. Start work with run_in_background=true and wait for the completion notification")
	}
	return t.runForeground(ctx, cwd, args.Command, args.Description, wait)
}

func longForegroundSleep(command string) bool {
	first := strings.TrimSpace(command)
	if i := strings.IndexAny(first, ";&|\n"); i >= 0 {
		first = first[:i]
	}
	args := strings.Fields(first)
	if len(args) < 2 || args[0] != "sleep" {
		return false
	}
	units := map[byte]float64{'d': 86400, 'h': 3600, 'm': 60, 's': 1}
	var seconds float64
	for _, arg := range args[1:] {
		scale := 1.0
		if factor, ok := units[arg[len(arg)-1]]; ok {
			scale = factor
			arg = arg[:len(arg)-1]
		}
		n, err := strconv.ParseFloat(arg, 64)
		if err != nil || n < 0 {
			return false
		}
		seconds += n * scale
	}
	return seconds >= 25
}

func (t shellTool) taskStarted(task *backgroundTask) model.ToolOutput {
	data := map[string]any{"stdout": "", "stderr": "", "interrupted": false, "backgroundTaskId": task.id}
	text := "Running in background: " + task.id
	if t.owner.taskCompleted != nil {
		text += ". Completion will be reported automatically. End the turn if waiting; do not poll or sleep."
	}
	return model.ToolOutput{Text: text, Data: data}
}

func (t shellTool) runForeground(ctx context.Context, cwd, command, description string, timeout time.Duration) (model.ToolOutput, error) {
	task, err := t.start(ctx, cwd, command, description, false, timeout)
	if err != nil {
		return model.ToolOutput{}, err
	}
	return t.awaitForeground(ctx, task, timeout == 0, autoBackgroundAfter)
}

const autoBackgroundAfter = 60 * time.Second
const shellStallAfter = 90 * time.Second

func (t shellTool) awaitForeground(ctx context.Context, task *backgroundTask, automatic bool, after time.Duration) (model.ToolOutput, error) {
	var promote <-chan time.Time
	if automatic {
		timer := time.NewTimer(after)
		defer timer.Stop()
		promote = timer.C
	}
	var waitErr error
	select {
	case <-task.done:
	case <-ctx.Done():
		waitErr = ctx.Err()
	case <-promote:
		if t.owner.promote(ctx, task) {
			return t.taskStarted(task), nil
		}
		select {
		case <-task.done:
		default:
			waitErr = ctx.Err()
			if waitErr == nil {
				waitErr = errors.New("unable to move command to background: task owner closed or at capacity")
			}
		}
	}
	if waitErr != nil {
		task.cancel()
		<-task.done
	}
	data := map[string]any{"stdout": task.stdout.String(), "stderr": task.stderr.String(), "interrupted": waitErr != nil || task.status == "killed"}
	return model.ToolOutput{Text: task.output.String(), OutputFile: task.output.OutputPath(), Data: data}, errors.Join(task.err, waitErr)
}

func (r *BackgroundTasks) promote(ctx context.Context, task *backgroundTask) bool {
	r.mu.Lock()
	if r.closed || r.ctx.Err() != nil || ctx.Err() != nil || r.active >= maxActiveBackgroundTasks {
		r.mu.Unlock()
		return false
	}
	select {
	case <-task.done:
		r.mu.Unlock()
		return false
	default:
	}
	r.publishLocked(task)
	r.mu.Unlock()
	r.announce(task)
	return true
}

func (r *BackgroundTasks) publishLocked(task *backgroundTask) {
	task.announced = make(chan struct{})
	r.tasks[task.id] = task
	r.active++
}

func (r *BackgroundTasks) announce(task *backgroundTask) {
	defer close(task.announced)
	if r.taskStarted != nil {
		r.taskStarted(task.id)
	}
}

func (t shellTool) start(ctx context.Context, cwd, command, description string, publish bool, timeout time.Duration) (*backgroundTask, error) {
	r := t.owner
	if strings.TrimSpace(command) == "" {
		return nil, errors.New("shell command is required")
	}
	setup, cancelSetup := context.WithCancel(ctx)
	stop := context.AfterFunc(r.ctx, cancelSetup)
	defer stop()
	defer cancelSetup()
	snapshot, err := r.snapshot.prepare(setup, r.shell)
	if err != nil {
		return nil, err
	}
	env := t.env
	if snapshot != "" {
		env = maps.Clone(env)
		env["GCODE_BASH_SNAPSHOT"] = snapshot
	}
	r.mu.Lock()
	var started *backgroundTask
	defer func() {
		r.mu.Unlock()
		if started != nil {
			r.announce(started)
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.closed {
		return nil, errors.New("task owner is closed")
	}
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	if publish && r.active >= maxActiveBackgroundTasks {
		return nil, errors.New("this task owner has reached its 64 active background task limit")
	}
	token := make([]byte, 12)
	if _, err := rand.Read(token); err != nil {
		return nil, err
	}
	var taskCtx context.Context
	var cancel context.CancelFunc
	if timeout > 0 {
		taskCtx, cancel = context.WithTimeout(r.ctx, timeout)
	} else {
		taskCtx, cancel = context.WithCancel(r.ctx)
	}
	cmd, err := newShellCommand(taskCtx, cwd, r.shell, command, env)
	if err != nil {
		cancel()
		return nil, err
	}
	task := &backgroundTask{id: "task_" + hex.EncodeToString(token), command: command, description: description, cancel: cancel, done: make(chan struct{}), status: "running", exitCode: -1}
	task.output.ctx, task.output.openOutput = taskCtx, r.openOutput
	cmd.Stdout = io.MultiWriter(&task.output, &task.stdout)
	cmd.Stderr = io.MultiWriter(&task.output, &task.stderr)
	if err := cmd.Start(); err != nil {
		if taskCtx.Err() == nil {
			err = fmt.Errorf("%w: %w", ErrShellUnavailable, err)
		}
		cancel()
		return nil, err
	}
	task.startedAt = time.Now()
	var stopWatch func()
	if !publish && timeout == 0 {
		stopWatch = task.watchSilence(shellStallAfter)
	}
	if publish {
		r.publishLocked(task)
		started = task
	}
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer cancel()
		err := cmd.Wait()
		if stopWatch != nil {
			stopWatch()
		}
		err = errors.Join(err, task.output.Close())
		r.mu.Lock()
		_, published := r.tasks[task.id]
		var report model.ToolOutput
		if published && r.taskCompleted != nil {
			// Promotion is decided under the same lock as closing task.done.
			// Saving a long preview must not block inspection or cancellation.
			r.mu.Unlock()
			var saveErr error
			report, saveErr = task.completionOutput()
			err = errors.Join(err, saveErr)
			r.mu.Lock()
		}
		task.mu.Lock()
		task.finishedAt = time.Now()
		task.exitCode = cmd.ProcessState.ExitCode()
		task.err = err
		switch {
		case taskCtx.Err() != nil:
			task.status = "killed"
			task.err = taskCtx.Err()
			if task.stalled.Load() {
				task.err = fmt.Errorf("command stalled: no stdout or stderr for %s", shellStallAfter)
			}
		case err != nil:
			task.status = "failed"
		default:
			task.status = "completed"
		}
		task.mu.Unlock()
		if published {
			r.active--
			r.completed = append(r.completed, task.id)
			if len(r.completed) > maxCompletedBackgroundTasks {
				delete(r.tasks, r.completed[0])
				r.completed = r.completed[1:]
			}
		}
		close(task.done)
		r.mu.Unlock()
		if published && r.taskCompleted != nil {
			<-task.announced
			r.taskCompleted(task.detail(), report)
		}
	}()
	return task, nil
}

func (task *backgroundTask) watchSilence(limit time.Duration) func() {
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		timer := time.NewTimer(limit)
		defer timer.Stop()
		for {
			select {
			case <-done:
				return
			case <-timer.C:
				task.output.preview.Lock()
				last := task.output.lastWrite
				task.output.preview.Unlock()
				if last.IsZero() {
					last = task.startedAt
				}
				remaining := limit - time.Since(last)
				if remaining <= 0 {
					task.stalled.Store(true)
					task.cancel()
					return
				}
				timer.Reset(remaining)
			}
		}
	}()
	return func() { close(done); <-stopped }
}

func (task *backgroundTask) completionOutput() (model.ToolOutput, error) {
	text := task.output.String()
	report := model.ToolOutput{Text: truncateChars(text, 2048), OutputFile: task.output.OutputPath()}
	if len(report.Text) == len(text) || report.OutputFile != "" || task.output.streamErr != nil {
		return report, nil
	}
	// The command fits in the normal tool window but not in a notification.
	if err := task.output.preserve(); err != nil {
		return report, task.output.Close()
	}
	err := task.output.Close()
	report.OutputFile = task.output.OutputPath()
	return report, err
}

func (r *BackgroundTasks) find(id string) (*backgroundTask, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	task := r.tasks[id]
	if task == nil {
		return nil, fmt.Errorf("task %q is not owned by this execution owner or its completed result has expired", id)
	}
	return task, nil
}

func (t *backgroundTask) snapshot() map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	data := map[string]any{"task_id": t.id, "task_type": "local_shell", "status": t.status, "command": t.command, "description": t.description, "output": t.output.String()}
	if t.status != "running" {
		data["exit_code"] = t.exitCode
	}
	if t.err != nil {
		data["error"] = t.err.Error()
	}
	return data
}

type bashOutputTool struct{ owner *BackgroundTasks }

func (bashOutputTool) Concurrent() bool { return true }
func (bashOutputTool) Definition() model.Tool {
	return toolDefinition("bash_output", "Read detailed output from a background shell task. Do not poll.", map[string]any{
		"task_id": map[string]any{"type": "string", "minLength": 1, "description": "Background task ID returned by shell."},
		"block":   map[string]any{"type": "boolean", "default": true, "description": "Set false for an immediate snapshot."},
		"timeout": map[string]any{"type": "integer", "minimum": 0, "maximum": 600, "default": 30, "description": "Wait in seconds"},
	}, "task_id")
}
func (t bashOutputTool) Execute(ctx context.Context, _ string, raw json.RawMessage) (model.ToolOutput, error) {
	var args struct {
		ID      string `json:"task_id"`
		Block   *bool  `json:"block"`
		Timeout *int   `json:"timeout"`
	}
	if err := decodeToolInput(raw, &args); err != nil {
		return model.ToolOutput{}, err
	}
	timeout := 30
	if args.Timeout != nil {
		timeout = *args.Timeout
	}
	if timeout < 0 || timeout > 600 {
		return model.ToolOutput{}, errors.New("timeout must be 0..600 seconds")
	}
	task, err := t.owner.find(args.ID)
	if err != nil {
		return model.ToolOutput{}, err
	}
	if err := ctx.Err(); err != nil {
		return model.ToolOutput{}, err
	}
	block := args.Block == nil || *args.Block
	if block && timeout > 0 {
		timer := time.NewTimer(time.Duration(timeout) * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return model.ToolOutput{}, ctx.Err()
		case <-task.done:
		case <-timer.C:
		}
	}
	snapshot := task.snapshot()
	retrieval := "success"
	if snapshot["status"] == "running" {
		retrieval = "not_ready"
		if block {
			retrieval = "timeout"
		}
	}
	data := map[string]any{"retrieval_status": retrieval, "task": snapshot}
	output, err := json.Marshal(data)
	return model.ToolOutput{Text: string(output), Data: data, OutputFile: task.output.OutputPath()}, err
}

type killShellTool struct{ owner *BackgroundTasks }

func (killShellTool) Concurrent() bool { return true }
func (killShellTool) Definition() model.Tool {
	return toolDefinition("kill_shell", "Stop a background shell and its child processes.", map[string]any{
		"task_id": map[string]any{"type": "string", "minLength": 1, "description": "Background task ID returned by shell."},
	}, "task_id")
}
func (t killShellTool) Execute(ctx context.Context, _ string, raw json.RawMessage) (model.ToolOutput, error) {
	var args struct {
		ID string `json:"task_id"`
	}
	if err := decodeToolInput(raw, &args); err != nil {
		return model.ToolOutput{}, err
	}
	if err := ctx.Err(); err != nil {
		return model.ToolOutput{}, err
	}
	task, err := t.owner.find(args.ID)
	if err != nil {
		return model.ToolOutput{}, err
	}
	task.cancel()
	select {
	case <-ctx.Done():
		return model.ToolOutput{}, ctx.Err()
	case <-task.done:
	}
	snapshot := task.snapshot()
	data := map[string]any{
		"task_id": task.id, "message": "Task stopped",
		"description": snapshot["description"], "command": snapshot["command"], "status": snapshot["status"],
	}
	output, err := json.Marshal(data)
	return model.ToolOutput{Text: string(output), Data: data}, err
}

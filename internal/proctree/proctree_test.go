package proctree

import (
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestPipeWaitRearmsGraceOnActivity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stdout, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		stderr, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		pipes := &pipeReaders{activity: make(chan struct{}), done: make(chan struct{})}
		done := make(chan struct{})
		go func() {
			pipes.wait(stdout, stderr)
			close(done)
		}()
		synctest.Wait()
		for range 3 {
			time.Sleep(exitStdioGrace - time.Nanosecond)
			pipes.activity <- struct{}{}
		}
		pipes.done <- struct{}{}
		pipes.done <- struct{}{}
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("pipe wait did not finish")
		}
	})
}

// A command's processes are the kernel's first choice when memory runs out,
// so a runaway script dies before the agent that ran it.
func TestRunMakesTheCommandTheFirstOOMVictim(t *testing.T) {
	if _, err := os.Stat("/proc/self/oom_score_adj"); err != nil {
		t.Skip("no oom_score_adj on this platform")
	}
	var output []byte
	code, err := Run(t.Context(), Command{
		Script: "sleep 0.1; cat /proc/self/oom_score_adj", Dir: t.TempDir(),
		Shell:  func() (Shell, error) { return Shell{Path: "/bin/sh", Args: []string{"-c"}}, nil },
		OnData: func(_ bool, chunk []byte) error { output = append(output, chunk...); return nil },
	})
	if err != nil || code != 0 || strings.TrimSpace(string(output)) != "1000" {
		t.Fatalf("code %d, err %v, oom_score_adj %q", code, err, output)
	}
}

// The legacy WSL launcher is %SystemRoot%'s, wherever Windows is installed (pi 1.4.0).
func TestBashShellFindsTheWSLLauncherUnderSystemRoot(t *testing.T) {
	root := func(value string) func(string) string { return func(string) string { return value } }
	stdin := func(path string, getenv func(string) string) bool { return bashShell(path, getenv).Via == ViaStdin }
	if !stdin(`e:\win\System32\bash.exe`, root(`E:\Win`)) || stdin(`C:\Windows\System32\bash.exe`, root(`E:\Win`)) {
		t.Fatal("WSL launcher not recognized under SystemRoot")
	}
	if !stdin(`D:\Windows\Sysnative\bash.exe`, root("")) || stdin(`D:\Git\bin\bash.exe`, root("")) {
		t.Fatal("conventional WSL launcher path not recognized")
	}
}

// Git Bash gets the command in PI_BASH_COMMAND, whole however long, and its children do not
// inherit it (pi 1.8 #12340). The runner is plain bash, so it runs here too.
func TestEnvTransportRunsTheWholeCommand(t *testing.T) {
	if _, err := os.Stat("/bin/bash"); err != nil {
		t.Skip("no /bin/bash")
	}
	// $LINENO is left out: macOS's bash 3.2 numbers eval'd lines from 1, Git Bash (bash 5) as bash -c does.
	script := "x='" + strings.Repeat("a", 9000) + "'\necho ${#x}\necho \"${PI_BASH_COMMAND-unset}\""
	var output []byte
	code, err := Run(t.Context(), Command{
		Script: script, Dir: t.TempDir(),
		Shell: func() (Shell, error) {
			return Shell{Path: "/bin/bash", Args: []string{"-c", windowsEnvCommandRunner}, Via: ViaEnv}, nil
		},
		OnData: func(_ bool, chunk []byte) error { output = append(output, chunk...); return nil },
	})
	if err != nil || code != 0 || string(output) != "9000\nunset\n" {
		t.Fatalf("code %d, err %v, output %q", code, err, output)
	}
}

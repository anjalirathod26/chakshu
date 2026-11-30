package incident

import (
	"fmt"
	"os"
	"syscall"
)

// KillAction specifies the enforcement action to apply to an agent process.
type KillAction string

const (
	ActionPause     KillAction = "PAUSE"     // SIGSTOP (suspends execution)
	ActionResume    KillAction = "RESUME"    // SIGCONT (resumes execution)
	ActionTerminate KillAction = "TERMINATE" // SIGTERM (graceful shutdown)
	ActionKill      KillAction = "KILL"      // SIGKILL (forceful termination)
)

// KillResult details the outcome of an emergency kill-switch operation.
type KillResult struct {
	PID     int        `json:"pid"`
	Action  KillAction `json:"action"`
	Success bool       `json:"success"`
	Message string     `json:"message"`
}

// EnforceKillSwitch sends the appropriate OS signal to an agent process.
func EnforceKillSwitch(pid int, action KillAction) KillResult {
	if pid <= 0 {
		return KillResult{
			PID:     pid,
			Action:  action,
			Success: false,
			Message: "invalid process ID",
		}
	}

	proc, err := os.FindProcess(pid)
	if err != nil {
		return KillResult{
			PID:     pid,
			Action:  action,
			Success: false,
			Message: fmt.Sprintf("failed to find process: %v", err),
		}
	}

	var sig syscall.Signal
	switch action {
	case ActionPause:
		sig = syscall.SIGSTOP
	case ActionResume:
		sig = syscall.SIGCONT
	case ActionTerminate:
		sig = syscall.SIGTERM
	case ActionKill:
		sig = syscall.SIGKILL
	default:
		sig = syscall.SIGTERM
	}

	if err := proc.Signal(sig); err != nil {
		return KillResult{
			PID:     pid,
			Action:  action,
			Success: false,
			Message: fmt.Sprintf("signal %v delivery failed: %v", sig, err),
		}
	}

	return KillResult{
		PID:     pid,
		Action:  action,
		Success: true,
		Message: fmt.Sprintf("successfully delivered signal %v (%s) to pid %d", sig, action, pid),
	}
}

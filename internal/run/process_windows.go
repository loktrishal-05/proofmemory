package run

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

const (
	createSuspended      = 0x00000004
	createNoWindow       = 0x08000000
	processSuspendResume = 0x0800
	processSetQuota      = 0x0100
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	createJobObject          = kernel32.NewProc("CreateJobObjectW")
	assignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	terminateJobObject       = kernel32.NewProc("TerminateJobObject")
	resumeProcess            = syscall.NewLazyDLL("ntdll.dll").NewProc("NtResumeProcess")
)

func startProcess(cmd *exec.Cmd, tree bool) (func() error, func(), error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	if !tree {
		if err := cmd.Start(); err != nil {
			return nil, nil, err
		}
		return cmd.Process.Kill, func() {}, nil
	}

	// Assign the suspended process before it can start any descendants.
	job, _, callErr := createJobObject.Call(0, 0)
	if job == 0 {
		return nil, nil, fmt.Errorf("CreateJobObjectW: %w", callErr)
	}
	closeJob := func() { syscall.CloseHandle(syscall.Handle(job)) }
	cmd.SysProcAttr.CreationFlags |= createSuspended
	if err := cmd.Start(); err != nil {
		closeJob()
		return nil, nil, err
	}
	killJob := func() error {
		ok, _, err := terminateJobObject.Call(job, 1)
		if ok == 0 {
			return err
		}
		return nil
	}

	if err := assignAndResume(job, cmd.Process.Pid); err != nil {
		cmd.Process.Kill()
		killJob()
		cmd.Wait()
		closeJob()
		return nil, nil, err
	}
	return killJob, closeJob, nil
}

func assignAndResume(job uintptr, pid int) error {
	rights := uint32(processSetQuota | syscall.PROCESS_TERMINATE | processSuspendResume)
	process, err := syscall.OpenProcess(rights, false, uint32(pid))
	if err != nil {
		return fmt.Errorf("OpenProcess: %w", err)
	}
	defer syscall.CloseHandle(process)
	ok, _, err := assignProcessToJobObject.Call(job, uintptr(process))
	if ok == 0 {
		return fmt.Errorf("AssignProcessToJobObject: %w", err)
	}
	status, _, _ := resumeProcess.Call(uintptr(process))
	if int32(status) < 0 {
		return fmt.Errorf("NtResumeProcess: NTSTATUS 0x%08x", uint32(status))
	}
	return nil
}

func processSignal(*os.ProcessState) string { return "" }

//go:build windows

package main

import (
	"fmt"
	"runtime"
	"syscall"
	"sync"
	"unsafe"
)

const (
	whKeyboardLL        = 13
	whMouseLL           = 14
	hcAction            = 0
	keyboardHookExtended = 0x01
	wmQuit       = 0x0012
	wmKeyDown    = 0x0100
	wmKeyUp      = 0x0101
	wmSysKeyDown = 0x0104
	wmSysKeyUp   = 0x0105
)

type lowLevelKeyboardEvent struct {
	VKCode   uint32
	ScanCode uint32
	Flags    uint32
	Time     uint32
	Extra    uintptr
}

type lowLevelMouseEvent struct {
	X, Y      int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	Extra     uintptr
}

type nativeMessage struct {
	HWnd    uintptr
	Message uint32
	_       uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	X, Y    int32
	Private uint32
}

type keyboardHookEvent struct {
	VKCode   uint32
	ScanCode uint32
	Flags    uint32
	Message  uint32
}

type mouseHookEvent struct {
	Message   uint32
	MouseData uint32
}

type windowsInputHooks struct {
	threadID uint32
	done     chan struct{}
}

type windowsInputEventKind uint8

const (
	windowsInputKeyboard windowsInputEventKind = iota
	windowsInputMouse
)

type windowsInputEvent struct {
	kind     windowsInputEventKind
	keyboard keyboardHookEvent
	mouse    mouseHookEvent
}

// windowsInputEventQueue is an unbounded FIFO shared by the low-level
// keyboard and mouse hooks. The callbacks only append and signal; processing
// happens on the platform worker goroutine. This preserves event order and
// avoids silently dropping key-up events when a buffered channel fills.
type windowsInputEventQueue struct {
	mu     sync.Mutex
	events []windowsInputEvent
	head   int
	wake   chan struct{}
}

func newWindowsInputEventQueue() *windowsInputEventQueue {
	return &windowsInputEventQueue{wake: make(chan struct{}, 1)}
}

func (q *windowsInputEventQueue) push(event windowsInputEvent) {
	if q == nil {
		return
	}
	q.mu.Lock()
	q.events = append(q.events, event)
	q.mu.Unlock()

	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *windowsInputEventQueue) pop() (windowsInputEvent, bool) {
	if q == nil {
		return windowsInputEvent{}, false
	}
	q.mu.Lock()
	defer q.mu.Unlock()

	if q.head >= len(q.events) {
		return windowsInputEvent{}, false
	}
	event := q.events[q.head]
	q.events[q.head] = windowsInputEvent{}
	q.head++

	if q.head == len(q.events) {
		q.events = q.events[:0]
		q.head = 0
	} else if q.head >= 1024 && q.head*2 >= len(q.events) {
		remaining := copy(q.events, q.events[q.head:])
		q.events = q.events[:remaining]
		q.head = 0
	}
	return event, true
}

var (
	hookUser32          = syscall.NewLazyDLL("user32.dll")
	setWindowsHookExW   = hookUser32.NewProc("SetWindowsHookExW")
	unhookWindowsHookEx = hookUser32.NewProc("UnhookWindowsHookEx")
	callNextHookEx     = hookUser32.NewProc("CallNextHookEx")
	getMessageW         = hookUser32.NewProc("GetMessageW")
	translateMessage     = hookUser32.NewProc("TranslateMessage")
	dispatchMessageW     = hookUser32.NewProc("DispatchMessageW")
	peekMessageW         = hookUser32.NewProc("PeekMessageW")
	postThreadMessageW   = hookUser32.NewProc("PostThreadMessageW")
	hookKernel32         = syscall.NewLazyDLL("kernel32.dll")
	getCurrentThreadID   = hookKernel32.NewProc("GetCurrentThreadId")
	getModuleHandleW     = hookKernel32.NewProc("GetModuleHandleW")
)

func startWindowsInputHooks(events *windowsInputEventQueue) (*windowsInputHooks, error) {
	if events == nil {
		return nil, fmt.Errorf("Windows input event queue is nil")
	}
	ready := make(chan error, 1)
	hooks := &windowsInputHooks{done: make(chan struct{})}
	go hooks.run(events, ready)
	if err := <-ready; err != nil {
		<-hooks.done
		return nil, err
	}
	return hooks, nil
}

func (h *windowsInputHooks) run(events *windowsInputEventQueue, ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(h.done)

	threadID, _, _ := getCurrentThreadID.Call()
	h.threadID = uint32(threadID)

	// Force creation of this thread's message queue before publishing readiness.
	var msg nativeMessage
	peekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)

	// Match the working hook implementation: low-level hooks are global,
	// but their callbacks run on this installing thread. Supplying the
	// process module handle avoids the NULL hMod global-hook failure mode.
	module, _, moduleErr := getModuleHandleW.Call(0)
	if module == 0 {
		ready <- fmt.Errorf("GetModuleHandleW: %w", hookCallError(moduleErr))
		return
	}

	keyboardCallback := syscall.NewCallback(func(code, wParam, lParam uintptr) uintptr {
		if code == hcAction {
			event := (*lowLevelKeyboardEvent)(unsafe.Pointer(lParam))
			switch uint32(wParam) {
			case wmKeyDown, wmSysKeyDown, wmKeyUp, wmSysKeyUp:
				if isApplicationSyntheticInput(event.Extra) {
					break
				}
				events.push(windowsInputEvent{
					kind: windowsInputKeyboard,
					keyboard: keyboardHookEvent{
						VKCode: event.VKCode, ScanCode: event.ScanCode, Flags: event.Flags, Message: uint32(wParam),
					},
				})
			}
		}
		result, _, _ := callNextHookEx.Call(0, code, wParam, lParam)
		return result
	})
	mouseCallback := syscall.NewCallback(func(code, wParam, lParam uintptr) uintptr {
		if code == hcAction {
			switch uint32(wParam) {
			case 0x0201, 0x0202, 0x0204, 0x0205, 0x0207, 0x0208, 0x020B, 0x020C:
				event := (*lowLevelMouseEvent)(unsafe.Pointer(lParam))
				events.push(windowsInputEvent{
					kind: windowsInputMouse,
					mouse: mouseHookEvent{Message: uint32(wParam), MouseData: event.MouseData},
				})
			}
		}
		result, _, _ := callNextHookEx.Call(0, code, wParam, lParam)
		return result
	})

	keyboardHook, _, keyboardErr := setWindowsHookExW.Call(whKeyboardLL, keyboardCallback, module, 0)
	if keyboardHook == 0 {
		ready <- fmt.Errorf("SetWindowsHookExW(WH_KEYBOARD_LL): %w", hookCallError(keyboardErr))
		return
	}
	mouseHook, _, mouseErr := setWindowsHookExW.Call(whMouseLL, mouseCallback, module, 0)
	if mouseHook == 0 {
		unhookWindowsHookEx.Call(keyboardHook)
		ready <- fmt.Errorf("SetWindowsHookExW(WH_MOUSE_LL): %w", hookCallError(mouseErr))
		return
	}

	ready <- nil
	defer unhookWindowsHookEx.Call(mouseHook)
	defer unhookWindowsHookEx.Call(keyboardHook)

	for {
		result, _, err := getMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		switch int32(result) {
		case -1:
			// A message-loop failure is terminal; the hooks are removed by defers.
			_ = err
			return
		case 0:
			return
		default:
			translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			dispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
}

func hookCallError(err error) error {
	if err == nil || err == syscall.Errno(0) {
		return syscall.EINVAL
	}
	return err
}

func (h *windowsInputHooks) Close() {
	if h == nil {
		return
	}
	postThreadMessageW.Call(uintptr(h.threadID), wmQuit, 0, 0)
	<-h.done
}

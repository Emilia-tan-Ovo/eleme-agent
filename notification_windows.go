//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// One temporary slot per Windows user and interactive session. Only the
// desktop creates it. No listening socket, preferences or launch messages.
type receiptLink struct{ path, mutex string }

func localReceiptLink() (receiptLink, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return receiptLink{}, err
	}
	var session uint32
	if err := windows.ProcessIdToSessionId(uint32(os.Getpid()), &session); err != nil {
		return receiptLink{}, err
	}
	return receiptLink{
		path: filepath.Join(base, "ElemeAgent", fmt.Sprintf("monitor-%d.tmp", session)),
		// Wails v2 single-instance signal. Presence alone proves nothing
		// about the version of the running window or its monitoring state.
		mutex: "wails-app-" + dashboardUniqueID + "sim",
	}, nil
}

func readLocalReceipt() (desktopReceipt, string) {
	link, err := localReceiptLink()
	if err != nil {
		return desktopReceipt{}, "unavailable"
	}
	return link.read()
}

func openLocalReceipts() receiptWriter {
	link, err := localReceiptLink()
	if err != nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(link.path), 0700); err != nil {
		return nil
	}
	writer, err := link.open()
	if err != nil {
		return nil
	}
	return writer
}

const receiptBytes = 2048

type receiptFile struct{ f *os.File }

// CREATE_NEW refuses to clobber existing files. Windows removes this slot
// on exit (including a crash). The extra byte-range lock proves the
// writer is still present even if another reader holds the file open.
func (l receiptLink) open() (*receiptFile, error) {
	path, err := windows.UTF16PtrFromString(l.path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(path, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE, nil,
		windows.CREATE_NEW, windows.FILE_ATTRIBUTE_TEMPORARY|windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
	if err != nil {
		return nil, err
	}
	w := &receiptFile{os.NewFile(uintptr(h), l.path)}
	if err := windows.LockFileEx(h, windows.LOCKFILE_FAIL_IMMEDIATELY|windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0,
		&windows.Overlapped{Offset: receiptBytes}); err != nil {
		w.close()
		return nil, err
	}
	return w, nil
}

func (w *receiptFile) close() { _ = w.f.Close() }

// A busy or abandoned slot is never an excuse to block either process.
func lockReceipt(h windows.Handle, flags uint32) error {
	for end := time.Now().Add(50 * time.Millisecond); ; {
		err := windows.LockFileEx(h, flags|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, receiptBytes, 0, &windows.Overlapped{})
		if !errors.Is(err, windows.ERROR_LOCK_VIOLATION) || time.Now().After(end) {
			return err
		}
		time.Sleep(time.Millisecond)
	}
}

func (w *receiptFile) write(r desktopReceipt) error {
	buf, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if len(buf) > receiptBytes {
		return io.ErrShortBuffer
	}
	h := windows.Handle(w.f.Fd())
	if err := lockReceipt(h, windows.LOCKFILE_EXCLUSIVE_LOCK); err != nil {
		return err
	}
	defer windows.UnlockFileEx(h, 0, receiptBytes, 0, &windows.Overlapped{})
	_, err = w.f.WriteAt(append(buf, bytes.Repeat([]byte{' '}, receiptBytes-len(buf))...), 0)
	return err
}

func (l receiptLink) read() (desktopReceipt, string) {
	var empty desktopReceipt
	name, err := windows.UTF16PtrFromString(l.mutex)
	if err != nil {
		return empty, "unavailable"
	}
	m, err := windows.OpenMutex(windows.SYNCHRONIZE, false, name)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return empty, "not_running"
	}
	if err != nil {
		return empty, "unavailable"
	}
	// Do not hold the Wails single-instance mutex while reading.
	windows.CloseHandle(m)
	path, err := windows.UTF16PtrFromString(l.path)
	if err != nil {
		return empty, "unavailable"
	}
	h, err := windows.CreateFile(path, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return empty, "no_receipt"
	}
	if err != nil {
		return empty, "unavailable"
	}
	f := os.NewFile(uintptr(h), l.path)
	defer f.Close()
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &info) != nil || info.NumberOfLinks != 1 ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || info.FileAttributes&windows.FILE_ATTRIBUTE_TEMPORARY == 0 {
		return empty, "invalid_receipt"
	}
	if err := lockReceipt(h, 0); err != nil {
		return empty, "timeout"
	}
	var buf [receiptBytes]byte
	if _, err := f.ReadAt(buf[:], 0); err != nil {
		return empty, "no_receipt"
	}
	if err := windows.LockFileEx(h, windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0,
		&windows.Overlapped{Offset: receiptBytes}); !errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return empty, "no_receipt"
	}
	var r desktopReceipt
	if json.Unmarshal(buf[:], &r) != nil {
		return empty, "invalid_receipt"
	}
	return r, ""
}

package main

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// A one-way channel. The desktop accepts no commands from a status reader.
type receiptWriter interface {
	write(desktopReceipt) error
	close()
}

type desktopTarget struct {
	cursor        trackCursor
	nearSent      bool
	last, failure dispatch
}

type desktopReporter struct {
	now func() time.Time
	// Guarded by App.alertMu along with the actual alert state.
	snapshot desktopReceipt
	account  string
	loginGap bool
	strict   bool // once a full identity appears, never fall back to a tail
	progress map[string]*desktopTarget

	// Serialize publications; never hold a monitoring/alert lock for I/O.
	mu     sync.Mutex
	writer receiptWriter
	done   chan struct{}
}

// A receipt is optional; the identity check is not. A failed IPC setup
// must not quietly switch a verified desktop back to matching by tail.
func (a *App) startReceipts(origin string) {
	w := openLocalReceipts()
	a.beginReceipts(origin, time.Now, w)
	if w != nil {
		go a.receiptHeartbeat()
	}
}

// Set up once before starting desktop monitoring. Loopback tests inject
// their own writer and clock independently of the real-time heartbeat.
func (a *App) beginReceipts(origin string, now func() time.Time, w receiptWriter) {
	a.browser.receiptReader = newDesktopReader(origin, now)
	a.receipts = &desktopReporter{now: now, writer: w, done: make(chan struct{})}
	a.receipts.reset()
	a.publishReceipt()
}

func (d *desktopReporter) reset() {
	var salt [32]byte
	rand.Read(salt[:])
	d.snapshot = desktopReceipt{Version: receiptVersion, Salt: hex.EncodeToString(salt[:]), State: "waiting"}
	d.account = ""
	d.loginGap = false
	d.progress = make(map[string]*desktopTarget)
}

// Identity and pending messages have the same lifetime. User settings
// and monitoring controls are not account contents and are untouched.
func (a *App) checkedWatch(t *Tracker) *Tracker {
	d, ob := a.receipts, t.observation
	login := t.LoginRequired || ob != nil && ob.login
	if !t.Stale {
		switched := ob != nil && ob.account != "" && ob.account != d.account
		if (d.account != "" && (login || switched)) || (login && (a.watch.active || a.pending != nil)) {
			// Preserve just the anonymous interruption timer on logout.
			// A missing header during rendering is not a logout.
			gap := login && (d.loginGap || a.watch.active && !a.sight.unpaid)
			d.reset()
			d.loginGap = gap
			a.watch, a.pending = orderWatch{}, nil
			if !gap {
				a.sight = sightWatch{}
			}
		}
		if ob != nil && ob.account != "" && !login {
			d.account = ob.account
		}
	}
	// A full identity permanently selects checked matching, even if its
	// first timestamp is stale. A new full ID cannot complete or retry a
	// legacy watch just because their tails happen to match.
	if !d.strict && ob != nil && ob.key != "" {
		d.strict = true
		a.watch, a.pending, a.sight = orderWatch{}, nil, sightWatch{}
	}
	watch := d.observe(t)
	watch.LoginRequired = login
	if watch.Order != nil {
		d.loginGap = false
	} else if !d.strict && !login {
		// Older pages supply only the original tracker. Preserve its
		// notifications, never its contents in a per-order receipt.
		if t.Order != nil && !t.Stale {
			d.loginGap = false
		}
		return t
	}
	return watch
}

func (a *App) receiptHeartbeat() {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-a.receipts.done:
			return
		case <-tick.C:
			a.publishReceipt()
		}
	}
}

func (a *App) endReceipts() {
	d := a.receipts
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.close()
}

// Caller holds d.mu.
func (d *desktopReporter) close() {
	if d.writer != nil {
		close(d.done)
		d.writer.close()
		d.writer = nil
	}
}

func (a *App) publishReceipt() {
	d := a.receipts
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.writer == nil {
		return
	}
	// Snapshot the monitor generation and the reading together. A new
	// monitoring loop must not inherit a previous loop's active status.
	a.monitorMu.Lock()
	a.alertMu.Lock()
	r := d.snapshot
	r.Within = a.alertM
	r.InitFailed = a.notifyErr != nil
	r.Active, r.Every = a.monitorActive, a.monitorEvery
	a.alertMu.Unlock()
	a.monitorMu.Unlock()
	if !r.Active {
		r.State = "waiting"
	}
	r.Published = d.now().UTC()
	// Retire a failed channel rather than leave an old positive receipt
	// visible until timeout. Local desktop notifications still operate.
	if err := d.writer.write(r); err != nil {
		d.close()
	}
}

// Copy only for the internal watch. The frontend and the legacy tools
// must never see a different identifier in OrderRef. Unverifiable reads
// are gaps, not evidence of a transition on the previous target.
func (d *desktopReporter) observe(t *Tracker) *Tracker {
	r := &d.snapshot
	watch := *t
	watch.Order = nil
	ob := t.observation
	switch {
	case t.Error != "" || t.PageKind == "error":
		r.State = "interrupted"
	case t.Stale:
		r.State = "stale"
	case t.Order == nil || ob == nil || ob.key == "" || t.LoginRequired:
		r.State = "target_unverified"
	default:
		tag := digest(r.Salt, ob.key)
		prev := d.progress[tag]
		if prev == nil && len(d.progress) >= 300 {
			r.State = "tracking_limit"
			return &watch
		}
		if prev == nil {
			prev = &desktopTarget{}
		}
		if issue := prev.cursor.observe(ob.row, ob.readAt); issue != "" {
			r.State = issue
			return &watch
		}
		d.progress[tag] = prev
		r.Tag, r.ReadAt, r.Updated = tag, ob.readAt, ob.row.updated.UTC()
		r.Last, r.Failure = prev.last, prev.failure
		r.State = "tracking"
		if ob.row.finished() {
			r.State = "ended"
		} else if ob.row.Status == "pending_payment" {
			r.State = "pending_payment"
		}
		order := *t.Order
		order.OrderRef = tag
		if prev.nearSent || ob.row.distance == nil || *ob.row.distance != order.DistanceM {
			order.DistanceM = 0
		}
		watch.Order = &order
	}
	return &watch
}

// Called under alertMu for both the initial attempt and a pending retry.
func (a *App) dispatch(n pendingNotification) error {
	err := a.notify(n.title, n.body)
	if d := a.receipts; d != nil {
		result := dispatch{At: d.now().UTC(), Tag: n.tag, Event: n.event, Result: "dispatched"}
		target := d.progress[n.tag]
		if target == nil {
			return err
		}
		if err != nil {
			result.Result = "failed"
			target.failure = result
		} else if n.event == eventNear {
			target.nearSent = true
		}
		target.last = result
		if n.tag == d.snapshot.Tag {
			d.snapshot.Last, d.snapshot.Failure = target.last, target.failure
		}
	}
	return err
}

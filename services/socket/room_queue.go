package socket

import (
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
)

// A bounded Vyukov-style MPSC ring. A producer takes the drain role only
// while commands are ready. Idle rooms have no goroutine. Each slot advances
// from free to published to free on its next lap, after the caller reads it.
type roomQueue struct {
	tail     atomic.Uint64
	draining atomic.Bool
	head     uint64
	slots    [16]roomSlot
	members  []*membership
}

type membership struct {
	socket *Socket
	left   atomic.Bool
}

type roomOp uint8

const (
	snapshot roomOp = iota
	join
	leave
)

type roomSlot struct {
	sequence atomic.Uint64
	done     sync.WaitGroup
	op       roomOp
	socket   *Socket
	view     []*membership
}

func (q *roomQueue) init() {
	for i := range q.slots {
		q.slots[i].sequence.Store(uint64(i))
	}
}

// A full ring applies backpressure. No producer can skip a pending mutation.
func (q *roomQueue) run(op roomOp, socket *Socket) []*membership {
	for {
		pos := q.tail.Load()
		slot := &q.slots[pos%uint64(len(q.slots))]
		if slot.sequence.Load() != pos || !q.tail.CompareAndSwap(pos, pos+1) {
			runtime.Gosched()
			continue
		}
		slot.done.Add(1)
		slot.socket, slot.op = socket, op
		slot.sequence.Store(pos + 1)
		if q.draining.CompareAndSwap(false, true) {
			q.drain()
		}
		slot.done.Wait()
		view := slot.view
		slot.socket, slot.view = nil, nil
		slot.sequence.Store(pos + uint64(len(q.slots)))
		return view
	}
}

func (q *roomQueue) drain() {
	for {
		slot := &q.slots[q.head%uint64(len(q.slots))]
		if slot.sequence.Load() != q.head+1 {
			// A producer may publish during handoff. Recheck before going idle.
			next := q.head + 1
			q.draining.Store(false)
			if slot.sequence.Load() != next || !q.draining.CompareAndSwap(false, true) {
				return
			}
			// Another drainer may have advanced head and released the role
			// between the sequence check and our CAS. Reload the current slot.
			continue
		}
		switch slot.op {
		case join:
			// Published readers only visit their original prefix.
			q.members = append(q.members, &membership{socket: slot.socket})
		case leave:
			for i, m := range q.members {
				if m.socket == slot.socket {
					m.left.Store(true)
					q.members = slices.Concat(q.members[:i], q.members[i+1:])
					break
				}
			}
		case snapshot:
			slot.view = q.members
		}
		q.head++
		slot.done.Done()
	}
}

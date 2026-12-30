package core

import (
	"context"
	"sync"
)

// Line is one log line.
type Line struct {
	// Timestamp is RFC 3339 in UTC, or empty if the source gave none.
	Timestamp string
	Text      string
	Truncated bool
}

func (l Line) size() int { return len(l.Timestamp) + len(l.Text) + 64 }

// Batch is what a reader receives at once. Skipped lines were dropped directly
// before Lines.
type Batch struct {
	Skipped int
	Lines   []Line
}

// queue holds a limited number of lines and bytes between the source and one
// reader. It has one writer and one reader.
type queue struct {
	maxLines int
	maxBytes int

	mu       sync.Mutex
	lines    []Line
	bytes    int
	skipped  int
	finished bool

	// Each holds at most one signal: something to read, or room to write.
	ready chan struct{}
	room  chan struct{}
}

func newQueue(maxLines, maxBytes int) *queue {
	return &queue{
		maxLines: maxLines,
		maxBytes: maxBytes,
		ready:    make(chan struct{}, 1),
		room:     make(chan struct{}, 1),
	}
}

// pushWait adds a line and waits for room. It returns false if ctx ends first.
func (q *queue) pushWait(ctx context.Context, line Line) bool {
	for {
		q.mu.Lock()
		if q.fits(line) {
			q.append(line)
			q.mu.Unlock()
			return true
		}
		q.mu.Unlock()
		select {
		case <-q.room:
		case <-ctx.Done():
			return false
		}
	}
}

// pushDrop adds a line at once. If there is no room, the oldest lines go.
func (q *queue) pushDrop(line Line) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for !q.fits(line) {
		q.bytes -= q.lines[0].size()
		q.lines[0] = Line{}
		q.lines = q.lines[1:]
		q.skipped++
	}
	q.append(line)
}

// fits always accepts a line into an empty queue, whatever its size.
func (q *queue) fits(line Line) bool {
	return len(q.lines) == 0 || len(q.lines) < q.maxLines && q.bytes+line.size() <= q.maxBytes
}

func (q *queue) append(line Line) {
	q.lines = append(q.lines, line)
	q.bytes += line.size()
	signal(q.ready)
}

// finish says that nothing more will be written.
func (q *queue) finish() {
	q.mu.Lock()
	q.finished = true
	q.mu.Unlock()
	signal(q.ready)
}

// take removes up to the given number of lines and bytes. Done is true once
// everything has been read and nothing more will come.
func (q *queue) take(maxLines, maxBytes int) (batch Batch, done bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	batch.Skipped = q.skipped
	q.skipped = 0
	count, size := 0, 0
	for count < len(q.lines) && count < maxLines {
		next := q.lines[count].size()
		if count > 0 && size+next > maxBytes {
			break
		}
		size += next
		count++
	}
	batch.Lines = append(batch.Lines, q.lines[:count]...)
	clear(q.lines[:count])
	q.lines = q.lines[count:]
	q.bytes -= size
	if len(q.lines) > 0 {
		signal(q.ready)
	}
	if count > 0 {
		signal(q.room)
	}
	return batch, q.finished && len(q.lines) == 0
}

func signal(channel chan struct{}) {
	select {
	case channel <- struct{}{}:
	default:
	}
}

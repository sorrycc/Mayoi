package main

import (
	"io/fs"
	"os"
	"slices"
	"time"

	"mayoi/internal/bg"
	"mayoi/internal/remote"
	"mayoi/internal/vfs"
)

// Local reads cannot be interrupted inside the filesystem. Keep at most
// two running per project; waiting requests live on their documents, so
// closing a tab removes its waiting work without a goroutine or queue.
const localReadLimit = 2

// localReadStuck is how long a read runs before it no longer holds its
// place, as one of a share that is gone, so that other files still open.
// It keeps running until the share answers.
const localReadStuck = 2 * time.Second

type localReader func(string, int64) (fs.FileInfo, []byte, error)

func (a *app) loadFile(d *document) {
	if remote.Is(d.path) {
		a.loadRemote(d)
		return
	}
	if d.sync == syncLoading || a.loadsClosed || d.dirty() {
		return
	}
	// A local file may be over the size the settings name, or too large
	// for the usual read. Which it is is told by a stat off the UI
	// thread, so that a slow mount holds no frame and the ordinary read
	// keeps its turn and its stuck detection. A retry of an ordinary
	// read stays ordinary: its file was under the sizes, and one grown
	// past them says so and is read the big way.
	if a.logThreshold() > 0 && d.sync != syncLoadFailed {
		d.sync, d.readingAt = syncLoading, time.Time{}
		path, root := d.path, a.root
		bg.Go(func() {
			info, err := os.Stat(path)
			a.post(func() {
				if !slices.Contains(a.docs, d) || d.path != path || a.root != root || d.sync != syncLoading {
					d.readDone()
					return
				}
				if err == nil && !info.IsDir() && (info.Size() > a.logThreshold() || info.Size() > maxOpenBytes) {
					a.loadLog(d)
					return
				}
				// The ordinary read takes it from here.
				d.localQueued = true
				a.startLocalReads(a.localReaderOf())
			})
		})
		return
	}
	// Keep the previous error available while a retry is running.
	d.sync, d.localQueued, d.readingAt = syncLoading, true, time.Time{}
	a.startLocalReads(a.localReaderOf())
}

// localReaderOf is the reader the ordinary local path uses, for tests
// to take the place of.
func (a *app) localReaderOf() localReader {
	if a.localRead != nil {
		return a.localRead
	}
	return vfs.ReadFileInfo
}

// readDone answers what waits for the document's read, as it ends or the
// document closes.
func (d *document) readDone() {
	waits := d.readWaits
	d.readWaits = nil
	for _, w := range waits {
		w()
	}
}

func (a *app) startLocalReads(read localReader) {
	if a.loadsClosed {
		return
	}
	for _, d := range a.docs {
		if a.localReads >= localReadLimit {
			break
		}
		if !d.localQueued {
			continue
		}
		d.localQueued = false
		a.localReads++
		// held is whether the read still counts; both change it on the UI
		// thread, as the read ends or as it is stuck.
		held := true
		stuck := a.localStuck
		if stuck == 0 {
			stuck = localReadStuck
		}
		timer := time.AfterFunc(stuck, func() {
			a.post(func() {
				if held {
					held = false
					a.localReads--
					a.startLocalReads(read)
				}
			})
		})
		path, root := d.path, a.root
		bg.Go(func() {
			info, data, err := read(path, maxOpenBytes)
			timer.Stop()
			a.post(func() {
				if held {
					held = false
					a.localReads--
				}
				if !a.loadsClosed && a.root == root && slices.Contains(a.docs, d) && d.path == path && d.sync == syncLoading && !d.dirty() {
					a.remoteLoaded(d, path, info, data, err)
				} else {
					d.readDone()
				}
				a.startLocalReads(read)
			})
		})
	}
}

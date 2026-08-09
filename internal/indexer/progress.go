package indexer

import "time"

// ProgressFunc is a callback invoked by the indexer at key pipeline points.
// It is always called serially — the caller does not need to add synchronization.
type ProgressFunc func(ProgressEvent)

// ProgressEvent describes a single progress update from the indexer.
type ProgressEvent struct {
	Stage        string        // "chunking" or "summarizing"
	Path         string        // repo-relative file path
	Done         bool          // false = file started; true = file finished
	Reused       bool          // summary was reused from cache (Done=true only)
	Failed       bool          // file was skipped or failed (Done=true only)
	Completed    int           // files finished in this stage so far
	Total        int           // total files in this stage
	FileDuration time.Duration // time spent on this file (Done=true only)
	TotalElapsed time.Duration // wall time since Index() started
}

package service

import (
	"ftpgo/internal/model"
	"ftpgo/internal/updater"

	"github.com/egoist/mygo"
)

type MenuActionEvent struct {
	Action string `json:"action"`
}

type FileDropPayload struct {
	Paths []string `json:"paths"`
	X     int      `json:"x"`
	Y     int      `json:"y"`
}

var (
	EventTransferProgress = mygo.NewEvent[model.TransferProgressBatch]("transfer:progress")
	EventTransferConflict = mygo.NewEvent[model.ConflictPrompt]("transfer:conflict")
	EventSessionState     = mygo.NewEvent[model.SessionStateEvent]("session:state")
	EventSessionHostKey   = mygo.NewEvent[model.HostKeyPrompt]("session:hostkey")
	EventLogEntry         = mygo.NewEvent[model.LogEntry]("log:entry")
	EventLogBatch         = mygo.NewEvent[model.LogEntryBatch]("log:batch")
	EventDirLoadProgress  = mygo.NewEvent[model.DirLoadProgressEvent]("dir:load_progress")
	EventFileDrop         = mygo.NewEvent[FileDropPayload]("file:drop")
	EventMenuAction       = mygo.NewEvent[MenuActionEvent]("menu:action")
	EventUpdateStatus     = mygo.NewEvent[updater.Status]("update:status")
	EventUpdateNotify     = mygo.NewEvent[UpdateNotifyPayload]("update:notify")
)

package service

import (
	"ftpgo/internal/model"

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
	EventEditorChanged    = mygo.NewEvent[model.EditorSyncEvent]("editor:changed")
	EventFileDrop         = mygo.NewEvent[FileDropPayload]("file:drop")
	EventMenuAction       = mygo.NewEvent[MenuActionEvent]("menu:action")
)

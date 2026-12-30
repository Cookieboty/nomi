package shellhandlers

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
)

func resumeConversationDeletes(s *convstore.Store) error {
	ids, err := s.PendingDeletes()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if result, deleteErr := s.Assets().Delete(id); deleteErr != nil {
			return deleteErr
		} else if err = s.RecordAssetCleanup(id, result); err != nil {
			return err
		}
		if err = s.PurgeDeleted(id); err != nil {
			return err
		}
		if OnConversationResourcesDeleted != nil {
			if err = OnConversationResourcesDeleted(id); err != nil {
				return err
			}
		}
		if err = s.FinishDelete(id); err != nil {
			return err
		}
	}
	return s.Assets().ResumeDeletes()
}

var BeforeConversationArchive func(string) error

func installConversationAttachments(r *contract.Router, s *convstore.Store, dlg ThemeDialogs) {
	contract.CallTyped(r, gen.ProcConversationsAttachmentUpload, func(ctx context.Context, _ contract.Caller, in gen.ConversationsAttachmentUploadInputT) (gen.ConversationsAttachmentUploadOutputT, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		b, err := base64.StdEncoding.DecodeString(in.Data)
		if err != nil {
			return nil, err
		}
		a, err := s.Assets().UploadChunk(in.Id, in.UploadId, in.Name, in.Source, in.Offset, in.Final, b)
		if err != nil || a == nil {
			return nil, err
		}
		return contract.Transcode[gen.ConversationsAttachmentUploadOutputT](a)
	})
	contract.CallTyped(r, gen.ProcConversationsAttachmentSaveAs, func(ctx context.Context, _ contract.Caller, in gen.ConversationsAttachmentSaveAsInputT) (gen.ConversationsAttachmentSaveAsOutputT, error) {
		var out gen.ConversationsAttachmentSaveAsOutputT
		operation, release, err := s.Operation(ctx, in.Id)
		if err != nil {
			return out, err
		}
		defer release()
		a, b, err := s.Assets().Read(in.Id, in.AttachmentId)
		if err != nil {
			return out, err
		}
		if dlg.SaveFile == nil {
			return out, errors.New("file dialog unavailable")
		}
		dest, err := dlg.SaveFile(i18n.T("ui.knowledge-local.download"), a.Name, "File", nil)
		if err != nil || dest == "" {
			return out, err
		}
		if err = operation.Err(); err != nil {
			return out, err
		}
		if err = s.CommitOperation(ctx, in.Id, func() error { return utils.WritePrivateFileAtomic(dest, b) }); err != nil {
			return out, err
		}
		out.Ok = true
		out.Path = &dest
		return out, nil
	})
	contract.CallTyped(r, gen.ProcConversationsDetachTab, func(_ context.Context, _ contract.Caller, in gen.ConversationsDetachTabInputT) (gen.ConversationsDetachTabOutputT, error) {
		err := s.DetachTab(in.Id)
		if err == nil {
			r.EmitTo("conversations.changed", map[string]any{"source": strVal(in.Source), "ids": []string{in.Id}, "index": true}, "chat")
		}
		return nil, err
	})
	contract.CallTyped(r, gen.ProcConversationsDeletionTasks, func(context.Context, contract.Caller, gen.ConversationsDeletionTasksInputT) (gen.ConversationsDeletionTasksOutputT, error) {
		tasks, err := s.DeletionTasks()
		if err != nil {
			return nil, err
		}
		return contract.Transcode[gen.ConversationsDeletionTasksOutputT](tasks)
	})
	contract.CallTyped(r, gen.ProcConversationsAttachmentsFork, func(_ context.Context, _ contract.Caller, in gen.ConversationsAttachmentsForkInputT) (gen.ConversationsAttachmentsForkOutputT, error) {
		_, messages, err := s.ArchiveSnapshot(in.From)
		if err != nil {
			return nil, err
		}
		if err = s.ReconcileAttachments(in.From, messages); err != nil {
			return nil, err
		}
		return nil, s.Assets().Fork(in.From, in.To)
	})
	contract.CallTyped(r, gen.ProcConversationsAttachmentImport, func(ctx context.Context, _ contract.Caller, in gen.ConversationsAttachmentImportInputT) (gen.ConversationsAttachmentImportOutputT, error) {
		b, err := base64.StdEncoding.DecodeString(in.Data)
		if err != nil {
			return gen.ConversationsAttachmentImportOutputT{}, err
		}
		a, err := s.Assets().Import(in.Id, "", in.Name, in.Source, b)
		if err != nil {
			return gen.ConversationsAttachmentImportOutputT{}, err
		}
		return contract.Transcode[gen.ConversationsAttachmentImportOutputT](a)
	})
	contract.CallTyped(r, gen.ProcConversationsAttachments, func(_ context.Context, _ contract.Caller, in gen.ConversationsAttachmentsInputT) (gen.ConversationsAttachmentsOutputT, error) {
		a, err := s.Assets().List(in.Id)
		if err != nil {
			return nil, err
		}
		out, err := contract.Transcode[gen.ConversationsAttachmentsOutputT](a)
		return contract.NonNilSlice(out), err
	})
	contract.CallTyped(r, gen.ProcConversationsAttachmentRead, func(_ context.Context, _ contract.Caller, in gen.ConversationsAttachmentReadInputT) (gen.ConversationsAttachmentReadOutputT, error) {
		a, b, err := s.Assets().Read(in.Id, in.AttachmentId)
		if err != nil {
			return gen.ConversationsAttachmentReadOutputT{}, err
		}
		meta, err := contract.Transcode[gen.ConversationsAttachmentReadOutputAttachment](a)
		if err != nil {
			return gen.ConversationsAttachmentReadOutputT{}, err
		}
		return gen.ConversationsAttachmentReadOutputT{
			Attachment: meta,
			Data:       base64.StdEncoding.EncodeToString(b),
		}, nil
	})
	contract.CallTyped(r, gen.ProcConversationsDeletionStatus, func(_ context.Context, _ contract.Caller, in gen.ConversationsDeletionStatusInputT) (gen.ConversationsDeletionStatusOutputT, error) {
		return s.DeletionStatus(in.Id)
	})
	contract.CallTyped(r, gen.ProcConversationsExportArchive, func(ctx context.Context, _ contract.Caller, in gen.ConversationsExportArchiveInputT) (gen.ConversationsExportArchiveOutputT, error) {
		var out gen.ConversationsExportArchiveOutputT
		operation, release, err := s.Operation(ctx, in.Id)
		if err != nil {
			return out, err
		}
		defer release()
		ctx = operation
		if dlg.SaveFile == nil {
			return out, errors.New("file dialog unavailable")
		}
		if BeforeConversationArchive != nil {
			if err := BeforeConversationArchive(in.Id); err != nil {
				return out, err
			}
		}
		meta, msgs, err := s.ArchiveSnapshot(in.Id)
		if err != nil {
			return out, err
		}
		if err = s.ReconcileAttachments(in.Id, msgs); err != nil {
			return out, err
		}
		dest, err := dlg.SaveFile(i18n.T("electron.common.export-conversation"), sanitizeConversationExportName(in.DefaultName, "zip"), "ZIP", []string{"zip"})
		if err != nil || dest == "" {
			return out, err
		}
		f, err := os.CreateTemp(filepath.Dir(dest), ".conversation-*.zip")
		if err != nil {
			return out, err
		}
		defer os.Remove(f.Name())
		err = f.Chmod(0600)
		if err == nil {
			err = s.Assets().Export(ctx, f, in.Id, meta, msgs)
		}
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			err = s.CommitOperation(ctx, in.Id, func() error { return os.Rename(f.Name(), dest) })
		}
		if err != nil {
			return out, err
		}
		out.Ok = true
		out.Path = &dest
		return out, nil
	})
	contract.CallTyped(r, gen.ProcConversationsImportArchive, func(ctx context.Context, _ contract.Caller, in gen.ConversationsImportArchiveInputT) (gen.ConversationsImportArchiveOutputT, error) {
		var out gen.ConversationsImportArchiveOutputT
		if dlg.PickFile == nil {
			return out, errors.New("file dialog unavailable")
		}
		src, err := dlg.PickFile(i18n.T("ui.attachments.import-archive"), "ZIP", []string{"zip"})
		if err != nil || src == "" {
			return out, err
		}
		if !strings.EqualFold(filepath.Ext(src), ".zip") {
			return out, &contract.Error{Code: "BAD_INPUT", Message: i18n.T("ui.attachments.zip-only")}
		}
		f, err := os.Open(src)
		if err != nil {
			return out, err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return out, err
		}
		a, objects, err := convassets.DecodeArchive(f, st.Size())
		if err != nil {
			return out, err
		}
		if err = ctx.Err(); err != nil {
			return out, err
		}
		idb := make([]byte, 16)
		if _, err = rand.Read(idb); err != nil {
			return out, err
		}
		id := "import_" + hex.EncodeToString(idb)
		var meta map[string]any
		if err = json.Unmarshal(a.Conversation, &meta); err != nil {
			return out, err
		}
		// 端点得在过滤前取：过滤后只剩可移植的展示字段，backend 不在白名单里。
		rawBackend, _ := meta["backend"].(string)
		// Content portability is not execution-authority portability.
		clean := map[string]any{}
		for _, key := range []string{"name", "title", "createdAt", "updatedAt", "archiveLedger"} {
			if value, ok := meta[key]; ok {
				clean[key] = value
			}
		}
		meta = clean
		meta["id"] = id
		// 归档自己的端点留着：CLI 会话导出的 zip 导回来仍属于那个端点（tabId / cliSessionId 是本机的，
		// 不进归档也不还原）。交互型薄客户端不支持把历史灌进新会话，退回 nomi。
		backend := "nomi"
		if builtin.IsBuiltinCliID(rawBackend) && !builtin.InteractiveOnly(rawBackend) {
			backend = rawBackend
		}
		meta["backend"] = backend
		if in.ProjectId != nil && *in.ProjectId != "" {
			meta["projectId"] = *in.ProjectId
		}
		meta["messages"] = nil
		// Rewrite only registered internal aliases, never arbitrary paths from text.
		for i, raw := range a.Messages {
			var message any
			if err = json.Unmarshal(raw, &message); err != nil {
				return out, err
			}
			message = rewriteArchiveReferences(message, id, a.Attachments)
			a.Messages[i], err = json.Marshal(message)
			if err != nil {
				return out, err
			}
		}
		mb, err := json.Marshal(meta)
		if err != nil {
			return out, err
		}
		importedArchive := a
		importedArchive.Attachments = append([]convassets.Attachment(nil), a.Attachments...)
		for i := range importedArchive.Attachments {
			importedArchive.Attachments[i].Source = "archive"
		}
		if err = ctx.Err(); err != nil {
			return out, err
		}
		if err = s.BeginArchiveImport(id); err != nil {
			return out, err
		}
		if err = s.Assets().ImportArchive(id, importedArchive, objects); err != nil {
			return out, err
		}
		if err = ctx.Err(); err != nil {
			_, _ = s.Assets().Delete(id)
			return out, err
		}
		if _, err = s.Put(mb, a.Messages, nil); err != nil {
			_, _ = s.Assets().Delete(id)
			return out, err
		}
		r.Emit("conversations.changed", map[string]any{"source": "archive", "index": true, "ids": []string{id}})
		if err = s.FinishArchiveImport(id); err != nil {
			return out, err
		}
		out.Ok = true
		out.Id = &id
		out.Backend = &backend
		if name, ok := meta["name"].(string); ok {
			out.Name = &name
		} else if title, ok := meta["title"].(string); ok {
			out.Name = &title
		}
		count := int64(len(a.Messages))
		out.Messages = &count
		return out, nil
	})
}

var archiveAttachmentURL = regexp.MustCompile(`chat-asset://attachments/[A-Za-z0-9_-]+/[a-f0-9]{24}`)

func rewriteArchiveReferences(v any, id string, refs []convassets.Attachment) any {
	switch value := v.(type) {
	case string:
		for _, a := range refs {
			value = archiveAttachmentURL.ReplaceAllStringFunc(value, func(url string) string {
				if strings.HasSuffix(url, "/"+a.ID) {
					return convassets.URL(id, a.ID)
				}
				return url
			})
			if strings.HasPrefix(a.Source, "chat-asset://") {
				value = strings.ReplaceAll(value, a.Source, convassets.URL(id, a.ID))
			}
		}
		return value
	case []any:
		for i, item := range value {
			value[i] = rewriteArchiveReferences(item, id, refs)
		}
		return value
	case map[string]any:
		for k, item := range value {
			value[k] = rewriteArchiveReferences(item, id, refs)
		}
		return value
	default:
		return v
	}
}

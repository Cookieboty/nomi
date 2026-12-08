package convassets

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

const MaxArchiveBytes = 512 << 20
const MaxArchiveEntries = 10000

type Archive struct {
	Format       string            `json:"format"`
	Version      int               `json:"version"`
	Complete     bool              `json:"complete"`
	Conversation json.RawMessage   `json:"conversation"`
	Messages     []json.RawMessage `json:"messages"`
	Attachments  []Attachment      `json:"attachments"`
}

func objectEntry(a Attachment) string {
	ext := ".bin"
	switch strings.Split(a.MIME, ";")[0] {
	case "text/plain":
		ext = ".txt"
	case "text/markdown":
		ext = ".md"
	case "text/csv":
		ext = ".csv"
	case "text/tab-separated-values":
		ext = ".tsv"
	case "application/json":
		ext = ".json"
	case "application/pdf":
		ext = ".pdf"
	}
	if a.Kind == "image" {
		switch a.MIME {
		case "image/png":
			ext = ".png"
		case "image/jpeg":
			ext = ".jpg"
		case "image/gif":
			ext = ".gif"
		case "image/webp":
			ext = ".webp"
		}
	}
	return "resources/" + a.Kind + "s/" + a.AssetID + ext
}

// Export holds a read lease for the duration of the frozen attachment snapshot.
// Missing resources fail; callers must atomically publish only successful ZIPs.
func (s *Store) Export(ctx context.Context, w io.Writer, conversation string, meta json.RawMessage, messages []json.RawMessage) error {
	unlock, e := s.lock()
	if e != nil {
		return e
	}
	defer unlock()
	if e := s.check(conversation); e != nil {
		return e
	}
	if e := validateMessages(messages); e != nil {
		return e
	}
	if !json.Valid(meta) {
		return ErrIntegrity
	}
	refs := append([]Attachment{}, s.state.References[conversation]...)
	if e := validateArchiveRecords(meta, messages, refs); e != nil {
		return e
	}
	a := Archive{Format: "nomi-conversation", Version: 1, Complete: true, Conversation: meta, Messages: messages, Attachments: refs}
	var size int64
	preflight := map[string]bool{}
	for _, r := range refs {
		if preflight[r.AssetID] {
			continue
		}
		preflight[r.AssetID] = true
		if e := ctx.Err(); e != nil {
			return e
		}
		if _, e := s.readLocked(r); e != nil {
			return fmt.Errorf("%s: %w", r.Name, e)
		}
		size += r.Size
		if size > MaxArchiveBytes {
			return errors.New("archive_too_large")
		}
	}
	if len(preflight)+4 > MaxArchiveEntries {
		return errors.New("too_many_archive_entries")
	}
	z := zip.NewWriter(&archiveBudgetWriter{w: w, ctx: ctx})
	var expanded int64
	write := func(name string, b []byte) error {
		expanded += int64(len(b))
		if len(b) > MaxBytes || expanded > MaxArchiveBytes {
			return errors.New("archive_too_large")
		}
		if e := ctx.Err(); e != nil {
			return e
		}
		f, e := z.Create(name)
		if e != nil {
			return e
		}
		_, e = f.Write(b)
		return e
	}
	b, e := json.MarshalIndent(a, "", "  ")
	if e != nil {
		return e
	}
	if e = write("conversation.json", b); e != nil {
		return e
	}
	manifest := struct {
		Format      string       `json:"format"`
		Version     int          `json:"version"`
		Complete    bool         `json:"complete"`
		Attachments []Attachment `json:"attachments"`
	}{a.Format, a.Version, true, refs}
	b, _ = json.MarshalIndent(manifest, "", "  ")
	if e = write("manifest.json", b); e != nil {
		return e
	}
	var md strings.Builder
	md.WriteString("# Conversation\n\n")
	for _, raw := range messages {
		var m struct {
			Role    string `json:"role"`
			Content string `json:"content"`
			ID      string `json:"id"`
		}
		if e = json.Unmarshal(raw, &m); e != nil {
			return e
		}
		fmt.Fprintf(&md, "## %s\n\n%s\n\n", m.Role, m.Content)
		for _, r := range refs {
			if r.MessageID == m.ID {
				label := strings.NewReplacer("[", "\\[", "]", "\\]", "\n", " ").Replace(r.Name)
				prefix := ""
				if r.Kind == "image" {
					prefix = "!"
				}
				fmt.Fprintf(&md, "%s[%s](%s)\n\n", prefix, label, objectEntry(r))
			}
		}
	}
	md.WriteString("## Original attachments\n\n")
	for _, r := range refs {
		label := strings.NewReplacer("[", "\\[", "]", "\\]", "\n", " ").Replace(r.Name)
		prefix := ""
		if r.Kind == "image" {
			prefix = "!"
		}
		fmt.Fprintf(&md, "%s[%s](%s)\n\n", prefix, label, objectEntry(r))
	}
	if e = write("transcript.md", []byte(md.String())); e != nil {
		return e
	}
	if e = write("README.md", []byte("# Conversation archive\n\nChat records and registered original attachments. Filenames and checksums are in manifest.json. This archive may contain private information. Do not execute attached files. External source files and credentials are not included.\n")); e != nil {
		return e
	}
	done := map[string]bool{}
	for _, r := range refs {
		if done[objectEntry(r)] {
			continue
		}
		done[objectEntry(r)] = true
		b, e = s.readLocked(r)
		if e != nil {
			return e
		}
		if e = write(objectEntry(r), b); e != nil {
			return e
		}
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	return z.Close()
}

// DecodeArchive validates every resource before the importer persists anything.
func DecodeArchive(reader io.ReaderAt, size int64) (Archive, map[string][]byte, error) {
	var a Archive
	if size < 0 || size > MaxArchiveBytes {
		return a, nil, errors.New("archive_too_large")
	}
	z, e := zip.NewReader(reader, size)
	if e != nil {
		return a, nil, e
	}
	if len(z.File) > MaxArchiveEntries {
		return a, nil, errors.New("too_many_archive_entries")
	}
	entries := map[string][]byte{}
	seen := map[string]bool{}
	var total uint64
	for _, f := range z.File {
		name := f.Name
		if name == "" || strings.Contains(name, "\\") || strings.HasPrefix(name, "/") || path.Clean(name) != name || name == ".." || strings.HasPrefix(name, "../") || strings.Contains(name, ":") || !f.Mode().IsRegular() {
			return a, nil, errors.New("unsafe_archive_entry")
		}
		key := strings.ToLower(name)
		if seen[key] {
			return a, nil, errors.New("duplicate_archive_entry")
		}
		seen[key] = true
		if f.UncompressedSize64 > MaxBytes {
			return a, nil, errors.New("archive_too_large")
		}
		total += f.UncompressedSize64
		if total > MaxArchiveBytes {
			return a, nil, errors.New("archive_too_large")
		}
		r, e := f.Open()
		if e != nil {
			return a, nil, e
		}
		b, e := io.ReadAll(io.LimitReader(r, MaxBytes+1))
		ce := r.Close()
		if e != nil {
			return a, nil, e
		}
		if ce != nil {
			return a, nil, ce
		}
		if len(b) > MaxBytes {
			return a, nil, errors.New("archive_too_large")
		}
		entries[name] = b
	}
	for _, required := range []string{"conversation.json", "manifest.json", "transcript.md", "README.md"} {
		if _, ok := entries[required]; !ok {
			return a, nil, ErrIntegrity
		}
	}
	if e = json.Unmarshal(entries["conversation.json"], &a); e != nil {
		return a, nil, e
	}
	if a.Format != "nomi-conversation" || a.Version != 1 || !a.Complete || len(a.Messages) == 0 || len(a.Attachments) > MaxArchiveEntries {
		return a, nil, errors.New("unsupported_archive")
	}
	if e = validateAttachments(a.Attachments); e != nil {
		return a, nil, e
	}
	if e = validateArchiveRecords(a.Conversation, a.Messages, a.Attachments); e != nil {
		return a, nil, e
	}
	var manifest struct {
		Format      string       `json:"format"`
		Version     int          `json:"version"`
		Complete    bool         `json:"complete"`
		Attachments []Attachment `json:"attachments"`
	}
	if e = json.Unmarshal(entries["manifest.json"], &manifest); e != nil {
		return a, nil, e
	}
	expected, _ := json.Marshal(a.Attachments)
	actual, _ := json.Marshal(manifest.Attachments)
	if manifest.Format != a.Format || manifest.Version != a.Version || !manifest.Complete || string(expected) != string(actual) {
		return a, nil, ErrIntegrity
	}
	allowed := map[string]bool{"manifest.json": true, "conversation.json": true, "transcript.md": true, "README.md": true}
	ids := map[string]bool{}
	objects := map[string][]byte{}
	for _, r := range a.Attachments {
		if !validID.MatchString(r.ID) || !validHash.MatchString(r.AssetID) || r.AssetID != r.SHA256 || (r.Kind != "image" && r.Kind != "file") || ids[r.ID] || r.Size < 0 || r.Name != cleanName(r.Name) {
			return a, nil, ErrIntegrity
		}
		ids[r.ID] = true
		name := objectEntry(r)
		allowed[name] = true
		b, ok := entries[name]
		if !ok || validatePayload(r, b) != nil {
			return a, nil, ErrIntegrity
		}
		objects[r.AssetID] = b
	}
	for name := range entries {
		if !allowed[name] {
			return a, nil, errors.New("undeclared_archive_entry")
		}
	}
	for _, m := range a.Messages {
		var v map[string]any
		if e = json.Unmarshal(m, &v); e != nil || v["id"] == nil {
			return a, nil, ErrIntegrity
		}
	}
	return a, objects, nil
}
func (s *Store) ImportArchive(conversation string, a Archive, objects map[string][]byte) error {
	unlock, e := s.lock()
	if e != nil {
		return e
	}
	defer unlock()
	if e := s.check(conversation); e != nil {
		return e
	}
	if len(s.state.References[conversation]) > 0 {
		return errors.New("target already has attachments")
	}
	if a.Format != "nomi-conversation" || a.Version != 1 || !a.Complete {
		return ErrIntegrity
	}
	if e := validateAttachments(a.Attachments); e != nil {
		return e
	}
	if e := validateArchiveRecords(a.Conversation, a.Messages, a.Attachments); e != nil {
		return e
	}
	for _, r := range a.Attachments {
		b, ok := objects[r.AssetID]
		if !ok || validatePayload(r, b) != nil {
			return ErrIntegrity
		}
	}
	for _, r := range a.Attachments {
		b, ok := objects[r.AssetID]
		if !ok || validatePayload(r, b) != nil {
			return ErrIntegrity
		}
		p, e := s.file(r.AssetID)
		if e != nil {
			return e
		}
		if e = atomicWrite(p, b); e != nil {
			return e
		}
	}
	s.state.References[conversation] = append([]Attachment{}, a.Attachments...)
	if e := s.save(); e != nil {
		delete(s.state.References, conversation)
		return e
	}
	return nil
}

func validateMessages(messages []json.RawMessage) error {
	if len(messages) == 0 {
		return errors.New("empty_conversation")
	}
	seen := map[string]bool{}
	for _, raw := range messages {
		var m struct {
			ID      string  `json:"id"`
			Role    string  `json:"role"`
			Content *string `json:"content"`
		}
		if json.Unmarshal(raw, &m) != nil || m.ID == "" || seen[m.ID] || m.Content == nil || (m.Role != "user" && m.Role != "assistant" && m.Role != "system") {
			return ErrIntegrity
		}
		seen[m.ID] = true
	}
	return nil
}

// Bound the actual compressed output as well as each expanded entry so every
// successful package is acceptable to the decoder's declared resource limits.
type archiveBudgetWriter struct {
	ctx context.Context
	w   io.Writer
	n   int64
}

func (w *archiveBudgetWriter) Write(b []byte) (int, error) {
	if w.ctx != nil {
		if err := w.ctx.Err(); err != nil {
			return 0, err
		}
	}
	if int64(len(b)) > MaxArchiveBytes-w.n {
		return 0, errors.New("archive_too_large")
	}
	n, e := w.w.Write(b)
	w.n += int64(n)
	return n, e
}

func validateArchiveRecords(meta json.RawMessage, messages []json.RawMessage, refs []Attachment) error {
	var info map[string]json.RawMessage
	if json.Unmarshal(meta, &info) != nil || info == nil {
		return ErrIntegrity
	}
	if e := validateMessages(messages); e != nil {
		return e
	}
	ids := map[string]bool{}
	for _, raw := range messages {
		var m struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(raw, &m)
		ids[m.ID] = true
	}
	for _, a := range refs {
		if a.MessageID != "" && !ids[a.MessageID] {
			return errors.New("attachment_message_missing")
		}
	}
	return nil
}

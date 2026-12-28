package shellhandlers

import (
	"context"
	"errors"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/studio"
)

func studioError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, studio.ErrBadInput):
		return &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
	case errors.Is(err, studio.ErrConflict):
		return &contract.Error{Code: "CONFLICT", Message: err.Error()}
	case errors.Is(err, studio.ErrNotFound):
		return &contract.Error{Code: "NOT_FOUND", Message: err.Error()}
	case errors.Is(err, studio.ErrEscape):
		return &contract.Error{Code: "FORBIDDEN", Message: err.Error()}
	default:
		return err
	}
}

func installStudio(r *contract.Router, svc *studio.Service) {
	contract.CallTyped(r, gen.ProcStudioListTemplates, func(_ context.Context, _ contract.Caller, in gen.StudioListTemplatesInputT) (gen.StudioListTemplatesOutputT, error) {
		studioType := ""
		if in.StudioType != nil {
			studioType = *in.StudioType
		}
		out, err := contract.Transcode[gen.StudioListTemplatesOutputT](svc.ListTemplates(studioType))
		if err != nil {
			return nil, err
		}
		return contract.NonNilSlice(out), nil
	})
	contract.CallTyped(r, gen.ProcStudioSaveAnswer, func(_ context.Context, _ contract.Caller, in gen.StudioSaveAnswerInputT) (gen.StudioSaveAnswerOutputT, error) {
		doc, err := svc.SaveAnswer(in.SessionId, in.MessageId, in.Title, in.Markdown)
		if err != nil {
			return gen.StudioSaveAnswerOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioSaveAnswerOutputT](doc)
	})
	contract.CallTyped(r, gen.ProcStudioListDocs, func(_ context.Context, _ contract.Caller, in gen.StudioListDocsInputT) (gen.StudioListDocsOutputT, error) {
		f, err := contract.Transcode[studio.ListFilter](in)
		if err != nil {
			return nil, err
		}
		out, err := contract.Transcode[gen.StudioListDocsOutputT](svc.ListDocs(f))
		if err != nil {
			return nil, err
		}
		return contract.NonNilSlice(out), nil
	})

	contract.CallTyped(r, gen.ProcStudioGetDoc, func(_ context.Context, _ contract.Caller, in gen.StudioGetDocInputT) (gen.StudioGetDocOutputT, error) {
		inc := in.IncludePayloads != nil && *in.IncludePayloads
		version := 0
		if in.Version != nil {
			version = int(*in.Version)
		}
		view, err := svc.GetVersion(in.DocId, version, inc)
		if err != nil {
			return gen.StudioGetDocOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioGetDocOutputT](view)
	})

	contract.CallTyped(r, gen.ProcStudioCreateDoc, func(_ context.Context, _ contract.Caller, in gen.StudioCreateDocInputT) (gen.StudioCreateDocOutputT, error) {
		req, err := contract.Transcode[studio.CreateDocInput](in)
		if err != nil {
			return gen.StudioCreateDocOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		doc, err := svc.CreateDoc(req)
		if err != nil {
			return gen.StudioCreateDocOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioCreateDocOutputT](doc)
	})

	contract.CallTyped(r, gen.ProcStudioDeleteDoc, func(_ context.Context, _ contract.Caller, in gen.StudioDeleteDocInputT) (gen.StudioDeleteDocOutputT, error) {
		if err := svc.DeleteDoc(in.DocId); err != nil {
			return nil, studioError(err)
		}
		return nil, nil
	})

	contract.CallTyped(r, gen.ProcStudioGetOutline, func(_ context.Context, _ contract.Caller, in gen.StudioGetOutlineInputT) (gen.StudioGetOutlineOutputT, error) {
		out, err := svc.GetOutline(in.DocId)
		if err != nil {
			return gen.StudioGetOutlineOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioGetOutlineOutputT](out)
	})

	contract.CallTyped(r, gen.ProcStudioGetItems, func(_ context.Context, _ contract.Caller, in gen.StudioGetItemsInputT) (gen.StudioGetItemsOutputT, error) {
		items, err := svc.GetItems(in.DocId, in.ItemIds)
		if err != nil {
			return nil, studioError(err)
		}
		out, err := contract.Transcode[gen.StudioGetItemsOutputT](items)
		if err != nil {
			return nil, err
		}
		return contract.NonNilSlice(out), nil
	})

	contract.CallTyped(r, gen.ProcStudioUpsertItems, func(_ context.Context, _ contract.Caller, in gen.StudioUpsertItemsInputT) (gen.StudioUpsertItemsOutputT, error) {
		req, err := contract.Transcode[studio.UpsertItemsInput](in)
		if err != nil {
			return gen.StudioUpsertItemsOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		doc, updated, err := svc.UpsertItems(req)
		if err != nil {
			return gen.StudioUpsertItemsOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioUpsertItemsOutputT](map[string]any{
			"document":       doc,
			"updatedItemIds": contract.NonNilSlice(updated),
		})
	})

	contract.CallTyped(r, gen.ProcStudioPatchItems, func(_ context.Context, _ contract.Caller, in gen.StudioPatchItemsInputT) (gen.StudioPatchItemsOutputT, error) {
		req, err := contract.Transcode[studio.PatchItemsInput](in)
		if err != nil {
			return gen.StudioPatchItemsOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		doc, err := svc.PatchItems(req)
		if err != nil {
			return gen.StudioPatchItemsOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioPatchItemsOutputT](doc)
	})

	contract.CallTyped(r, gen.ProcStudioUpdatePages, func(_ context.Context, _ contract.Caller, in gen.StudioUpdatePagesInputT) (gen.StudioUpdatePagesOutputT, error) {
		pages, err := contract.Transcode[[]studio.StudioPage](in.Pages)
		if err != nil {
			return gen.StudioUpdatePagesOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		expRev := 0
		if in.ExpectedRevision != nil {
			expRev = int(*in.ExpectedRevision)
		}
		doc, err := svc.UpdatePages(in.DocId, expRev, pages)
		if err != nil {
			return gen.StudioUpdatePagesOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioUpdatePagesOutputT](doc)
	})

	contract.CallTyped(r, gen.ProcStudioUpsertEdges, func(_ context.Context, _ contract.Caller, in gen.StudioUpsertEdgesInputT) (gen.StudioUpsertEdgesOutputT, error) {
		edges, err := contract.Transcode[[]studio.StudioEdge](in.Edges)
		if err != nil {
			return gen.StudioUpsertEdgesOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		expRev := 0
		if in.ExpectedRevision != nil {
			expRev = int(*in.ExpectedRevision)
		}
		rep := in.Replace != nil && *in.Replace
		doc, err := svc.UpsertEdges(in.DocId, expRev, edges, rep)
		if err != nil {
			return gen.StudioUpsertEdgesOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioUpsertEdgesOutputT](doc)
	})

	contract.CallTyped(r, gen.ProcStudioArrangeLayout, func(_ context.Context, _ contract.Caller, in gen.StudioArrangeLayoutInputT) (gen.StudioArrangeLayoutOutputT, error) {
		req, err := contract.Transcode[studio.ArrangeLayoutInput](in)
		if err != nil {
			return gen.StudioArrangeLayoutOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		doc, err := svc.ArrangeLayout(req)
		if err != nil {
			return gen.StudioArrangeLayoutOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioArrangeLayoutOutputT](doc)
	})

	contract.CallTyped(r, gen.ProcStudioAddComment, func(_ context.Context, _ contract.Caller, in gen.StudioAddCommentInputT) (gen.StudioAddCommentOutputT, error) {
		req, err := contract.Transcode[studio.AddCommentInput](in)
		if err != nil {
			return gen.StudioAddCommentOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		ann, doc, err := svc.AddComment(req)
		if err != nil {
			return gen.StudioAddCommentOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioAddCommentOutputT](map[string]any{
			"annotation": ann,
			"document":   doc,
		})
	})

	contract.CallTyped(r, gen.ProcStudioReplyComment, func(_ context.Context, _ contract.Caller, in gen.StudioReplyCommentInputT) (gen.StudioReplyCommentOutputT, error) {
		author := ""
		if in.Author != nil {
			author = *in.Author
		}
		ann, doc, err := svc.ReplyComment(in.DocId, in.AnnotationId, author, in.Body)
		if err != nil {
			return gen.StudioReplyCommentOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioReplyCommentOutputT](map[string]any{
			"annotation": ann,
			"document":   doc,
		})
	})

	contract.CallTyped(r, gen.ProcStudioResolveComment, func(_ context.Context, _ contract.Caller, in gen.StudioResolveCommentInputT) (gen.StudioResolveCommentOutputT, error) {
		var status, runID, summary string
		if in.Status != nil {
			status = *in.Status
		}
		if in.ResolvedByRunId != nil {
			runID = *in.ResolvedByRunId
		}
		if in.ResolutionSummary != nil {
			summary = *in.ResolutionSummary
		}
		ann, doc, err := svc.ResolveComment(in.DocId, in.AnnotationId, status, runID, summary)
		if err != nil {
			return gen.StudioResolveCommentOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioResolveCommentOutputT](map[string]any{
			"annotation": ann,
			"document":   doc,
		})
	})

	contract.CallTyped(r, gen.ProcStudioAcceptRevision, func(_ context.Context, _ contract.Caller, in gen.StudioAcceptRevisionInputT) (gen.StudioAcceptRevisionOutputT, error) {
		doc, err := svc.AcceptRevision(in.DocId, in.ItemIds)
		if err != nil {
			return gen.StudioAcceptRevisionOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioAcceptRevisionOutputT](doc)
	})

	contract.CallTyped(r, gen.ProcStudioListRevisions, func(_ context.Context, _ contract.Caller, in gen.StudioListRevisionsInputT) (gen.StudioListRevisionsOutputT, error) {
		revs, err := svc.ListRevisions(in.DocId)
		if err != nil {
			return nil, studioError(err)
		}
		out, err := contract.Transcode[gen.StudioListRevisionsOutputT](revs)
		if err != nil {
			return nil, err
		}
		return contract.NonNilSlice(out), nil
	})

	contract.CallTyped(r, gen.ProcStudioGetRevisionDiff, func(_ context.Context, _ contract.Caller, in gen.StudioGetRevisionDiffInputT) (gen.StudioGetRevisionDiffOutputT, error) {
		rev := 0
		if in.Revision != nil {
			rev = int(*in.Revision)
		}
		diff, err := svc.GetRevisionDiff(in.DocId, rev)
		if err != nil {
			return gen.StudioGetRevisionDiffOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioGetRevisionDiffOutputT](diff)
	})

	contract.CallTyped(r, gen.ProcStudioRestoreRevision, func(_ context.Context, _ contract.Caller, in gen.StudioRestoreRevisionInputT) (gen.StudioRestoreRevisionOutputT, error) {
		author := ""
		if in.Author != nil {
			author = *in.Author
		}
		doc, err := svc.RestoreRevision(in.DocId, int(in.Revision), author)
		if err != nil {
			return gen.StudioRestoreRevisionOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioRestoreRevisionOutputT](doc)
	})

	contract.CallTyped(r, gen.ProcStudioSummary, func(context.Context, contract.Caller, gen.StudioSummaryInputT) (gen.StudioSummaryOutputT, error) {
		return contract.Transcode[gen.StudioSummaryOutputT](svc.Summary())
	})

	contract.CallTyped(r, gen.ProcStudioHandoff, func(_ context.Context, _ contract.Caller, in gen.StudioHandoffInputT) (gen.StudioHandoffOutputT, error) {
		req, err := contract.Transcode[studio.HandoffInput](in)
		if err != nil {
			return gen.StudioHandoffOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		res, err := svc.Handoff(req)
		if err != nil {
			return gen.StudioHandoffOutputT{}, studioError(err)
		}
		return contract.Transcode[gen.StudioHandoffOutputT](res)
	})
}

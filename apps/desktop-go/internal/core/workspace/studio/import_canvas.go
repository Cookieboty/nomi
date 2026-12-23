package studio

// CanvasImageInput 描述一张待导入 Studio 空间画板（ui-canvas）的图片素材。
type CanvasImageInput struct {
	File   string
	Title  string
	Data   []byte
	Width  int
	Height int
}

// CanvasImportSummary 描述批量导入图片到 Studio 空间画板后的结果摘要。
type CanvasImportSummary struct {
	DocID          string
	StudioType     string
	Title          string
	ItemCount      int
	UpdatedItemIDs []string
	ChangedCount   int
	OpenComments   int
	HeadRevision   int
}

// HasCanvasStudio 判断当前 Studio 插件列表是否启用了 ui-canvas 空间画板。
func HasCanvasStudio(svc *Service) bool {
	if svc == nil {
		return false
	}
	for _, ed := range svc.ListPluginStudios() {
		if ed.StudioType == "ui-canvas" {
			return true
		}
	}
	return false
}

// ImportImagesToCanvas 校验或新建 ui-canvas 文档，写入图片素材并执行网格排布。
func ImportImagesToCanvas(svc *Service, convID, projectID, docID, title string, items []CanvasImageInput) (CanvasImportSummary, error) {
	if svc == nil {
		return CanvasImportSummary{}, ErrNotFound
	}
	var doc StudioDocument
	var err error
	if docID != "" {
		doc, err = svc.AuthorizeDocScope(docID, projectID, convID)
		if err != nil {
			return CanvasImportSummary{}, err
		}
		if doc.StudioType != "ui-canvas" {
			return CanvasImportSummary{}, ErrBadInput
		}
	} else {
		if title == "" {
			title = "Visual Drafts"
		}
		doc, err = svc.CreateDoc(CreateDocInput{
			StudioType: "ui-canvas",
			Title:      title,
			ProjectID:  projectID,
			SessionID:  convID,
		})
		if err != nil {
			return CanvasImportSummary{}, err
		}
	}
	specs := make([]UpsertItemSpec, 0, len(items))
	for idx, it := range items {
		assetURL, err := svc.WriteAsset(doc.ID, "assets/"+it.File, it.Data)
		if err != nil {
			return CanvasImportSummary{}, err
		}
		w, h := 480.0, 320.0
		if it.Width > 0 && it.Height > 0 {
			h = w * float64(it.Height) / float64(it.Width)
			if h < 180 {
				h = 180
			} else if h > 720 {
				h = 720
			}
		}
		specs = append(specs, UpsertItemSpec{
			Title:        it.Title,
			ContentType:  "image",
			Payload:      assetURL,
			ThumbnailRef: assetURL,
			Layout:       &StudioLayout{W: w, H: h, Order: idx},
			Provenance:   &StudioProvenance{SessionID: convID},
		})
	}
	doc, updated, err := svc.UpsertItems(UpsertItemsInput{
		DocID:   doc.ID,
		Author:  "agent",
		Summary: "Import images to canvas",
		Items:   specs,
	})
	if err != nil {
		return CanvasImportSummary{}, err
	}
	if arranged, err := svc.ArrangeLayout(ArrangeLayoutInput{
		DocID: doc.ID, Mode: "grid", Columns: 3, GapX: 48, GapY: 48,
	}); err == nil {
		doc = arranged
	}
	changedCount, openComments := 0, 0
	for _, item := range doc.Items {
		if item.Changed {
			changedCount++
		}
	}
	for _, ann := range doc.Annotations {
		if ann.Status == "open" {
			openComments++
		}
	}
	return CanvasImportSummary{
		DocID:          doc.ID,
		StudioType:     doc.StudioType,
		Title:          doc.Title,
		ItemCount:      len(doc.Items),
		UpdatedItemIDs: updated,
		ChangedCount:   changedCount,
		OpenComments:   openComments,
		HeadRevision:   doc.HeadRevision,
	}, nil
}

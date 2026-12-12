package bots

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
)

const maxParallelMapItems = 100

func execParallelMap(ctx context.Context, d NodeExecutorDeps, nctx NodeExecContext) (NodeExecResult, error) {
	cfg := nctx.Node.Config
	itemsExpr, _ := configString(cfg, "itemsExpr")
	rawItems, ok := ResolvePath(itemsExpr, nctx.Env)
	if !ok {
		return NodeExecResult{}, fmt.Errorf("parallel_map itemsExpr %q not found", itemsExpr)
	}
	rawItems = normalizeJSONValue(rawItems)
	items, ok := rawItems.([]any)
	if !ok {
		return NodeExecResult{}, fmt.Errorf("parallel_map itemsExpr %q is not a slice", itemsExpr)
	}
	if len(items) == 0 {
		return NodeExecResult{
			Output:        map[string]any{"items": []any{}, "count": 0},
			SelectedPorts: []string{"joined"},
		}, nil
	}
	if len(items) > maxParallelMapItems {
		return NodeExecResult{}, fmt.Errorf("%w: parallel_map items count %d exceeds limit %d", ErrBudgetExceeded, len(items), maxParallelMapItems)
	}

	maxConc, ok := configInt(cfg, "maxConcurrency")
	if !ok || maxConc <= 0 {
		maxConc = 3
	}
	if maxConc > len(items) {
		maxConc = len(items)
	}
	subType, _ := configString(cfg, "subNodeType")
	if subType == "" {
		subType = NodeTransform
	}
	subCfg, _ := cfg["subConfig"].(map[string]any)
	if subCfg == nil {
		subCfg = map[string]any{"template": "{{ item }}"}
	}

	results := make([]any, len(items))
	var totalUsage RunUsage
	var taintedAny bool
	var firstErr error
	var mu sync.Mutex
	subCtx, subCancel := context.WithCancel(ctx)
	defer subCancel()

	jobs := make(chan int, len(items))
	for i := range items {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < maxConc; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if subCtx.Err() != nil {
					return
				}
				childEnv := make(map[string]any, len(nctx.Env)+2)
				maps.Copy(childEnv, nctx.Env)
				childEnv["item"] = items[i]
				childEnv["index"] = i

				subNode := DAGNode{
					ID:     fmt.Sprintf("%s[%d]", nctx.Node.ID, i),
					Type:   subType,
					Label:  nctx.Node.Label,
					Config: subCfg,
				}
				res, err := executeNode(subCtx, d, NodeExecContext{
					Bot:  nctx.Bot,
					Run:  nctx.Run,
					Node: subNode,
					Env:  childEnv,
				})
				mu.Lock()
				if err != nil {
					if firstErr == nil {
						firstErr = err
						var pauseErr *PauseForHITL
						if errors.As(err, &pauseErr) {
							// A parent decision can never authorize all children.
							firstErr = fmt.Errorf("%w: parallel_map child %s requires individual approval", ErrActionDenied, subNode.ID)
						}
						subCancel()
					}
					mu.Unlock()
					return
				}
				results[i] = res.Output
				totalUsage.InputTokens += res.Usage.InputTokens
				totalUsage.OutputTokens += res.Usage.OutputTokens
				totalUsage.TotalTokens += res.Usage.TotalTokens
				totalUsage.CostUsd += res.Usage.CostUsd
				if res.Tainted {
					taintedAny = true
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return NodeExecResult{}, firstErr
	}
	return NodeExecResult{
		Output:        map[string]any{"items": results, "count": len(results)},
		SelectedPorts: []string{"joined"},
		Usage:         totalUsage,
		Tainted:       taintedAny,
	}, nil
}

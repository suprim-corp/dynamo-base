package core

import (
	"context"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/filter"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

func (a *App) ListRecords(ctx context.Context, col map[string]any, actor *Actor, q map[string][]string) (ListResult, error) {
	filterExpr := firstVal(q, "filter")
	sortExpr := firstVal(q, "sort")
	cursorVals, cursorPresent := q["cursor"]
	cursorToken := ""
	if len(cursorVals) > 0 {
		cursorToken = cursorVals[0]
	}

	if !actor.IsSuper() {
		for _, v := range []string{filterExpr, sortExpr} {
			if strings.Contains(v, "@collection.") || strings.Contains(v, "@request.") {
				return ListResult{}, &ForbiddenError{Message: "Only superusers can filter by @collection or @request fields."}
			}
		}
		exprs := filterExpr + " " + sortExpr
		for _, f := range collectionFields(col) {
			if !f.Hidden {
				continue
			}
			re := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(f.Name) + `\b`)
			if re.MatchString(exprs) {
				return ListResult{}, &ValidationError{Fields: map[string]string{"filter": "Unknown or invalid field."}}
			}
		}
	}

	if err := validateFilterRelationPaths(col, filterExpr); err != nil {
		return ListResult{}, err
	}
	filterProg, err := filter.Compile(filterExpr)
	if err != nil {
		return ListResult{}, &ValidationError{Fields: map[string]string{"filter": err.Error()}}
	}
	sortFields, sortSpec, err := normalizeSort(sortExpr)
	if err != nil {
		return ListResult{}, &ValidationError{Fields: map[string]string{"sort": err.Error()}}
	}
	params, err := parsePageParams(q)
	if err != nil {
		return ListResult{}, err
	}

	listRule := collectionRule(col, "listRule")
	if listRule == nil && !actor.IsSuper() {
		return ListResult{}, ErrForbidden
	}
	var ruleProg *filter.Program
	ruleExpr := ""
	if listRule != nil {
		ruleExpr = *listRule
		ruleProg, err = filter.Compile(ruleExpr)
		if err != nil {
			return ListResult{}, err
		}
	}

	plan := buildListPlan(col, filterExpr, sortFields, sortSpec)
	if cursorPresent && !plan.ordered {
		return ListResult{}, &ValidationError{Fields: map[string]string{
			"cursor": "Cursor pagination requires an indexed filter or sort.",
		}}
	}

	qmap := queryMap(q)
	now := time.Now()
	relResolver := newRelationResolver(a)
	match := func(rec map[string]any) (bool, error) {
		if ruleProg != nil {
			ruleCtx := &filter.Context{Record: rec, Auth: actor.AuthMap(), Query: qmap, Now: now}
			ruleRels, err := relResolver.contextFor(ctx, col, rec, ruleExpr)
			if err != nil {
				return false, err
			}
			ruleCtx.Relations = ruleRels
			ok, err := ruleProg.Match(ruleCtx)
			if err != nil || !ok {
				return false, err
			}
		}
		filterCtx := &filter.Context{Record: rec, Auth: actor.AuthMap(), Query: qmap, Now: now}
		filterRels, err := relResolver.filterContextFor(ctx, col, rec, actor, filterExpr)
		if err != nil {
			return false, err
		}
		filterCtx.Relations = filterRels
		return filterProg.Match(filterCtx)
	}
	if plan.ordered {
		return a.listOrdered(ctx, col, actor, params, cursorPresent, cursorToken, plan, match, q)
	}

	matched := make([]map[string]any, 0)
	nextToken := ""
	for {
		qr := plan.query
		qr.Cursor = nextToken
		batch, err := a.st.QueryRecords(ctx, qr)
		if err != nil {
			return ListResult{}, mapQueryError(err)
		}
		for _, cand := range batch.Items {
			ok, err := match(cand.Record)
			if err != nil {
				return ListResult{}, err
			}
			if ok {
				matched = append(matched, cand.Record)
			}
		}
		if batch.NextCursor == "" {
			break
		}
		nextToken = batch.NextCursor
	}

	if err := filter.SortRecords(matched, plan.sortSpec); err != nil {
		return ListResult{}, &ValidationError{Fields: map[string]string{"sort": err.Error()}}
	}
	pageItems, total, totalPages := slicePage(matched, params)
	if params.SkipTotal {
		total, totalPages = -1, -1
	}
	items, err := a.presentRecordsWithExpand(ctx, col, pageItems, actor, q)
	if err != nil {
		return ListResult{}, err
	}
	return ListResult{
		Page:       params.Page,
		PerPage:    params.PerPage,
		TotalItems: total,
		TotalPages: totalPages,
		Items:      items,
	}, nil
}

func (a *App) listOrdered(
	ctx context.Context,
	col map[string]any,
	actor *Actor,
	params pageParams,
	cursorPresent bool,
	cursorToken string,
	plan listPlan,
	match func(rec map[string]any) (bool, error),
	q map[string][]string,
) (ListResult, error) {
	cursorMode := cursorPresent
	pageSize := params.PerPage
	pageStart := (params.Page - 1) * pageSize
	if cursorMode {
		pageStart = 0
	}

	pageRaw := make([]map[string]any, 0, pageSize)
	matchedCount := 0
	nextCursor := ""
	nextToken := cursorToken
	stopped := false

	for !stopped {
		qr := plan.query
		qr.Cursor = nextToken
		batch, err := a.st.QueryRecords(ctx, qr)
		if err != nil {
			return ListResult{}, mapQueryError(err)
		}
		for i, cand := range batch.Items {
			ok, err := match(cand.Record)
			if err != nil {
				return ListResult{}, err
			}
			if !ok {
				continue
			}
			matchedCount++
			if matchedCount > pageStart && len(pageRaw) < pageSize {
				pageRaw = append(pageRaw, cand.Record)
				if cursorMode && len(pageRaw) == pageSize {
					if i == len(batch.Items)-1 && batch.NextCursor == "" {
						nextCursor = ""
					} else {
						nextCursor = cand.Cursor
					}
					stopped = true
					break
				}
				if !cursorMode && params.SkipTotal && matchedCount >= pageStart+pageSize {
					stopped = true
					break
				}
			}
		}
		if stopped {
			break
		}
		if batch.NextCursor == "" {
			break
		}
		nextToken = batch.NextCursor
	}

	total, totalPages := matchedCount, pagesFor(matchedCount, pageSize)
	if cursorMode || params.SkipTotal {
		total, totalPages = -1, -1
	}
	page := params.Page
	if cursorMode {
		page = 1
	}
	items, err := a.presentRecordsWithExpand(ctx, col, pageRaw, actor, q)
	if err != nil {
		return ListResult{}, err
	}
	return ListResult{
		Page:       page,
		PerPage:    pageSize,
		TotalItems: total,
		TotalPages: totalPages,
		Items:      items,
		NextCursor: nextCursor,
	}, nil
}

func pagesFor(total, perPage int) int {
	if total <= 0 || perPage <= 0 {
		return 0
	}
	return int(math.Ceil(float64(total) / float64(perPage)))
}

func presentRecords(col map[string]any, actor *Actor, records []map[string]any, fieldsParam string) []map[string]any {
	items := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		items = append(items, applyFields(presentRecord(col, rec, actor, false), fieldsParam))
	}
	return items
}

func mapQueryError(err error) error {
	if errors.Is(err, store.ErrInvalidCursor) {
		return &ValidationError{Fields: map[string]string{"cursor": "Invalid cursor."}}
	}
	return err
}

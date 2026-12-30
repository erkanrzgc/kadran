package github

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// Tek sorgu hem uçları hem de sıralama için gereken commit zamanını getirir.
const branchQuery = `query($owner:String!, $repo:String!) {
 repository(owner:$owner,name:$repo) {
   refs(refPrefix:"refs/heads/",first:100) {
     pageInfo { hasNextPage }
     nodes { name target { ... on Commit { oid committedDate } } }
   }
 }
}`

type branchNode struct {
	Name   string
	Target struct {
		OID           string
		CommittedDate time.Time
	}
}

type branchPage struct {
	Errors []struct{ Type string }
	Data   struct {
		Repository struct {
			Refs struct {
				PageInfo struct{ HasNextPage *bool }
				Nodes    []branchNode
			}
		}
	}
}

func (s *Service) ListBranches(ctx context.Context, owner, repo string) (*pb.ListBranchesResponse, error) {
	if err := validRepoRef(owner, repo); err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{"query": branchQuery, "variables": map[string]string{"owner": owner, "repo": repo}})
	if err != nil {
		return nil, err
	}
	var page branchPage
	err = s.withToken(ctx, func(token string) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.c.ep.api+"/graphql", bytes.NewReader(body))
		if err != nil {
			return errTransport
		}
		setAPIHeaders(req, token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.c.send(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if err := statusError(resp); err != nil {
			return err
		}
		if err := decodeJSON(resp.Body, &page); err != nil {
			return err
		}
		for _, issue := range page.Errors {
			if issue.Type == "RATE_LIMITED" {
				return rateLimit(resp.Header, s.now())
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return page.result()
}

func (p branchPage) result() (*pb.ListBranchesResponse, error) {
	refs := p.Data.Repository.Refs
	more := refs.PageInfo.HasNextPage
	if len(p.Errors) > 0 || more == nil || refs.Nodes == nil || len(refs.Nodes) > 100 {
		return nil, errResponse
	}
	slices.SortStableFunc(refs.Nodes, func(a, b branchNode) int { return b.Target.CommittedDate.Compare(a.Target.CommittedDate) })
	out := &pb.ListBranchesResponse{Truncated: *more}
	seen := map[string]bool{}
	for _, b := range refs.Nodes {
		if seen[b.Name] || !ValidBranch(b.Name) || !validSHA(b.Target.OID) || b.Target.CommittedDate.IsZero() {
			return nil, errResponse
		}
		seen[b.Name] = true
		out.Branches = append(out.Branches, &pb.GitBranch{Name: b.Name, CommitSha: b.Target.OID})
	}
	return out, nil
}

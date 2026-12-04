package emailsherlock

import (
	"context"

	"github.com/Emailsherlock1/go/genclient"
)

// Lookalike monitoring wire model aliases (generated in genclient).
type (
	// LookalikeCandidateList is the answer of Lookalike.Candidates: the
	// lookalikes of one domain, highest risk first, with the scan status.
	LookalikeCandidateList = genclient.ListLookalikeCandidates200Response
	// LookalikeCandidate is one lookalike domain with its state and risk.
	LookalikeCandidate = genclient.LookalikeCandidateResource
)

// LookalikeService groups the lookalike monitoring endpoints. Reached as
// Client.Lookalike. These calls consume no credits.
type LookalikeService struct {
	client *Client
}

// Candidates lists the lookalikes of a domain that one of your brands watches,
// highest risk first. It needs lookalike monitoring on your account. An empty
// list while Status is "scanning" means the first check has not finished yet.
func (s *LookalikeService) Candidates(ctx context.Context, domain string) (*LookalikeCandidateList, error) {
	if err := s.client.ensureKey(); err != nil {
		return nil, err
	}
	v, r, e := s.client.api.LookalikeMonitoringAPI.ListLookalikeCandidates(ctx, domain).Execute()
	return do(s.client, v, r, e)
}

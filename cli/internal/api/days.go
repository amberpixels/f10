package api

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
)

// ListDays read every project's Day for a page that is gone: the dashboard
// is about one project. The call stays in the API, which drops nothing
// inside v1, and says so.
func (s *dayService) ListDays(
	context.Context, *connect.Request[f10v1.ListDaysRequest],
) (*connect.Response[f10v1.ListDaysResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New(
		"the page of every project's Day is gone: read one project's Day with GetDay",
	))
}

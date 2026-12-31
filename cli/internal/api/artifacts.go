package api

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/taskfiles"
)

// MaxArtifact is the largest file GetArtifact sends, since a unary message
// carries the whole file.
const MaxArtifact = 8 << 20

// artifactTask is a task id safe to join into a storage path.
var artifactTask = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

type artifactService struct {
	sup   Supervisor
	kinds taskfiles.Registry
}

func (s *artifactService) ListArtifacts(
	ctx context.Context,
	req *connect.Request[f10v1.ListArtifactsRequest],
) (*connect.Response[f10v1.ListArtifactsResponse], error) {
	files, err := s.files(ctx, req.Msg.GetProject(), req.Msg.GetTask())
	if err != nil {
		return nil, err
	}

	files = taskfiles.Shown(files)
	out := make([]*f10v1.Artifact, len(files))

	for i, f := range files {
		out[i] = artifactOf(f)
	}

	return connect.NewResponse(&f10v1.ListArtifactsResponse{Artifacts: out}), nil
}

func (s *artifactService) GetArtifact(
	ctx context.Context,
	req *connect.Request[f10v1.GetArtifactRequest],
) (*connect.Response[f10v1.GetArtifactResponse], error) {
	m := req.Msg

	files, err := s.files(ctx, m.GetProject(), m.GetTask())
	if err != nil {
		return nil, err
	}

	f, err := pick(files, wordOf(m), m.GetName())
	if err != nil {
		return nil, err
	}

	content, err := os.ReadFile(f.Path)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("artifact %s: %w", m.GetName(), err))
	}

	return connect.NewResponse(&f10v1.GetArtifactResponse{Artifact: artifactOf(f), Content: content}), nil
}

// pick is the task's file of the kind word names, by its name: only a file
// the registry finds is served, so no name reaches outside the storage root.
func pick(files []*taskfiles.File, word, name string) (*taskfiles.File, error) {
	for _, f := range files {
		if f.Kind != word || f.Name != name {
			continue
		}

		if f.Size > MaxArtifact {
			return nil, connect.NewError(connect.CodeResourceExhausted,
				fmt.Errorf("%s is %d bytes, over the %d a call carries", name, f.Size, MaxArtifact))
		}

		return f, nil
	}

	return nil, connect.NewError(connect.CodeNotFound,
		fmt.Errorf("the task has no %s artifact named %q", word, name))
}

// artifactOf is f as the API gives it, its path left out.
func artifactOf(f *taskfiles.File) *f10v1.Artifact {
	return &f10v1.Artifact{
		KindName: f.Kind, Kind: enumOf(f.Kind), Name: f.Name, Title: f.Title,
		Size:     int32(min(f.Size, 1<<31-1)), //nolint:gosec // clamped
		Modified: timestamppb.New(f.Modified), ContentType: f.ContentType, Archived: f.Archived, Series: f.Series,
	}
}

func (s *artifactService) files(ctx context.Context, project, task string) ([]*taskfiles.File, error) {
	if !artifactTask.MatchString(task) {
		return nil, invalid(fmt.Sprintf("task %q is not a task id", task))
	}

	t, err := projectTarget(ctx, s.sup, project, "artifacts")
	if err != nil {
		return nil, err
	}

	return s.kinds.List(t.Layout.StorageRoot, task), nil
}

// enumOf is the enum's value for a kind's word, UNSPECIFIED for a kind the
// enum does not name.
func enumOf(word string) f10v1.ArtifactKind {
	return f10v1.ArtifactKind(f10v1.ArtifactKind_value["ARTIFACT_KIND_"+strings.ToUpper(word)])
}

// wordOf is the kind a message names: its word, else the enum an older
// client sets.
func wordOf(m interface {
	GetKindName() string
	GetKind() f10v1.ArtifactKind
},
) string {
	return cmp.Or(m.GetKindName(), kindWord(m.GetKind()))
}

func kindWord(k f10v1.ArtifactKind) string {
	return strings.ToLower(strings.TrimPrefix(k.String(), "ARTIFACT_KIND_"))
}

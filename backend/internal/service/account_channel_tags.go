package service

import (
	"context"
	"errors"
	"hash/fnv"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type AccountChannelTag struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Color        string `json:"color"`
	Archived     bool   `json:"archived"`
	Deleted      bool   `json:"deleted,omitempty"`
	AccountCount int64  `json:"account_count"`
}

type AccountChannelTagAssignment struct {
	AccountIDs   []int64 `json:"account_ids" binding:"required,min=1,dive,gt=0"`
	ChannelTagID *int64  `json:"channel_tag_id" binding:"required,gte=0"`
	OnlyUntagged bool    `json:"only_untagged"`
	Preview      *bool   `json:"preview" binding:"required"`
}

type AccountChannelTagAssignmentResult struct {
	Matched     int `json:"matched"`
	Changed     int `json:"changed"`
	Overwritten int `json:"overwritten"`
}

type AccountChannelTagManager interface {
	ListAccountChannelTags(ctx context.Context, includeDeleted bool) ([]AccountChannelTag, error)
	SaveAccountChannelTag(context.Context, AccountChannelTag) (*AccountChannelTag, error)
	DeleteAccountChannelTag(ctx context.Context, id, expectedCount int64) error
	AssignAccountChannelTag(context.Context, AccountChannelTagAssignment) (*AccountChannelTagAssignmentResult, error)
}

var (
	ErrChannelTagDenied          = infraerrors.Forbidden("CHANNEL_TAG_DENIED", "无权管理渠道标签")
	ErrChannelTagInvalid         = infraerrors.BadRequest("INVALID_CHANNEL_TAG", "渠道标签无效、已归档或已删除")
	ErrChannelTagNotFound        = infraerrors.NotFound("CHANNEL_TAG_NOT_FOUND", "渠道标签不存在")
	ErrChannelTagConflict        = infraerrors.Conflict("CHANNEL_TAG_CONFLICT", "渠道标签名称已存在")
	ErrChannelTagInUse           = infraerrors.Conflict("CHANNEL_TAG_IN_USE", "请先移除仍绑定此标签的账号")
	ErrChannelTagBindingsChanged = infraerrors.Conflict("CHANNEL_TAG_BINDINGS_CHANGED", "绑定账号数量有变化，请重新打开「管理渠道标签」后再试。")
	channelTagColorPattern       = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

type accountChannelTagFilterKey struct{}

// The account list, full-result bulk selection and export share the same filter.
// Zero explicitly selects untagged accounts. No filter means all accounts.
func WithAccountChannelTagFilter(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, accountChannelTagFilterKey{}, id)
}
func AccountChannelTagFilter(ctx context.Context) (int64, bool) {
	id, ok := ctx.Value(accountChannelTagFilterKey{}).(int64)
	return id, ok
}
func validateAccountChannelTagEdit(ctx context.Context, id *int64) error {
	if id == nil {
		return nil
	}
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return ErrChannelTagDenied
	}
	if *id < 0 {
		return ErrChannelTagInvalid
	}
	return nil
}

func (s *adminServiceImpl) channelTagRepo(ctx context.Context) (AccountChannelTagManager, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return nil, ErrChannelTagDenied
	}
	repo, ok := s.accountRepo.(AccountChannelTagManager)
	if !ok {
		return nil, errors.New("channel tag repository unavailable")
	}
	return repo, nil
}

func (s *adminServiceImpl) ListAccountChannelTags(ctx context.Context, includeDeleted bool) ([]AccountChannelTag, error) {
	repo, err := s.channelTagRepo(ctx)
	if err != nil {
		return nil, err
	}
	return repo.ListAccountChannelTags(ctx, includeDeleted)
}

func (s *adminServiceImpl) SaveAccountChannelTag(ctx context.Context, tag AccountChannelTag) (*AccountChannelTag, error) {
	repo, err := s.channelTagRepo(ctx)
	if err != nil {
		return nil, err
	}
	tag.Name = strings.TrimSpace(tag.Name)
	if tag.Name == "" || utf8.RuneCountInString(tag.Name) > 64 || strings.IndexFunc(tag.Name, unicode.IsControl) >= 0 {
		return nil, infraerrors.BadRequest("INVALID_CHANNEL_TAG_NAME", "渠道标签名称应为 1 至 64 个字符，不能含控制字符")
	}
	if tag.Color == "" && tag.ID == 0 {
		colors := [...]string{"#2563EB", "#16A34A", "#EA580C", "#9333EA", "#0D9488", "#DB2777", "#CA8A04", "#4F46E5"}
		hash := fnv.New32a()
		_, _ = hash.Write([]byte(tag.Name))
		tag.Color = colors[hash.Sum32()%uint32(len(colors))]
	}
	if !channelTagColorPattern.MatchString(tag.Color) {
		return nil, infraerrors.BadRequest("INVALID_CHANNEL_TAG_COLOR", "渠道标签颜色应为 #RRGGBB")
	}
	return repo.SaveAccountChannelTag(ctx, tag)
}

func (s *adminServiceImpl) DeleteAccountChannelTag(ctx context.Context, id, expectedCount int64) error {
	repo, err := s.channelTagRepo(ctx)
	if err != nil {
		return err
	}
	if id <= 0 || expectedCount < 0 {
		return ErrChannelTagInvalid
	}
	return repo.DeleteAccountChannelTag(ctx, id, expectedCount)
}

func (s *adminServiceImpl) AssignAccountChannelTag(ctx context.Context, req AccountChannelTagAssignment) (*AccountChannelTagAssignmentResult, error) {
	repo, err := s.channelTagRepo(ctx)
	if err != nil {
		return nil, err
	}
	if req.ChannelTagID == nil || *req.ChannelTagID < 0 || req.Preview == nil || len(req.AccountIDs) == 0 {
		return nil, ErrChannelTagInvalid
	}
	for _, id := range req.AccountIDs {
		if id <= 0 {
			return nil, ErrChannelTagInvalid
		}
	}
	return repo.AssignAccountChannelTag(ctx, req)
}

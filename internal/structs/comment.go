package structs

import (
	"strings"
	"time"

	"github.com/buger/jsonparser"
	"github.com/pkg/errors"
)

// Comment represents a NetEase Cloud Music track comment.
type Comment struct {
	CommentId  int64  `json:"comment_id"`
	Content    string `json:"content"`
	Time       int64  `json:"time"`
	TimeStr    string `json:"time_str"`
	LikedCount int64  `json:"liked_count"`
	User       User   `json:"user"`
}

// CommentPage represents a paginated NetEase song comment response.
type CommentPage struct {
	Comments []Comment
	HasMore  bool
	Total    *int64
}

// NewCommentPageFromJson parses a paginated NetEase song comment response.
// When includeHot is true (typically offset == 0), hotComments are prepended
// and deduplicated against comments.
func NewCommentPageFromJson(data []byte, includeHot bool) (CommentPage, error) {
	if len(data) == 0 {
		return CommentPage{}, errors.New("comment json is empty")
	}

	var page CommentPage
	if total, err := jsonparser.GetInt(data, "total"); err == nil && total >= 0 {
		page.Total = &total
	}
	seen := make(map[int64]struct{})
	if includeHot {
		for _, c := range parseCommentArray(data, "hotComments") {
			if c.CommentId != 0 {
				seen[c.CommentId] = struct{}{}
			}
			page.Comments = append(page.Comments, c)
		}
	}
	for _, c := range parseCommentArray(data, "comments") {
		if c.CommentId != 0 {
			if _, exists := seen[c.CommentId]; exists {
				continue
			}
			seen[c.CommentId] = struct{}{}
		}
		page.Comments = append(page.Comments, c)
	}
	if more, err := jsonparser.GetBoolean(data, "more"); err == nil {
		page.HasMore = more
	}
	return page, nil
}

// NewCommentsFromJson parses a NetEase song comment response.
func NewCommentsFromJson(data []byte) ([]Comment, error) {
	page, err := NewCommentPageFromJson(data, true)
	return page.Comments, err
}

func parseCommentArray(data []byte, key string) []Comment {
	var comments []Comment
	_, _ = jsonparser.ArrayEach(data, func(value []byte, _ jsonparser.ValueType, _ int, _ error) {
		var c Comment
		if id, err := jsonparser.GetInt(value, "commentId"); err == nil {
			c.CommentId = id
		}
		if content, err := jsonparser.GetString(value, "content"); err == nil {
			c.Content = strings.TrimSpace(content)
		}
		if ts, err := jsonparser.GetInt(value, "time"); err == nil {
			c.Time = ts
		}
		if tsStr, err := jsonparser.GetString(value, "timeStr"); err == nil {
			c.TimeStr = strings.TrimSpace(tsStr)
		}
		if c.TimeStr == "" && c.Time > 0 {
			c.TimeStr = time.UnixMilli(c.Time).Format("2006-01-02 15:04")
		}
		if liked, err := jsonparser.GetInt(value, "likedCount"); err == nil {
			c.LikedCount = liked
		}
		if u, err := NewUserFromJson(value, "user"); err == nil {
			c.User = u
		} else {
			if nick, nErr := jsonparser.GetString(value, "user", "nickname"); nErr == nil {
				c.User.Nickname = nick
			}
			if avatar, aErr := jsonparser.GetString(value, "user", "avatarUrl"); aErr == nil {
				c.User.AvatarUrl = avatar
			}
		}
		if c.Content != "" || c.CommentId != 0 {
			comments = append(comments, c)
		}
	}, key)
	return comments
}

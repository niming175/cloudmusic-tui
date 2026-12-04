package ui

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"
	"github.com/go-musicfox/netease-music/service"
	"github.com/mattn/go-runewidth"

	"github.com/go-musicfox/go-musicfox/internal/structs"
)

const (
	commentAvatarRows = 3
	commentAvatarCols = 6
	commentAvatarGap  = 2
	commentFetchPage  = 30
	commentFetchLimit = "30"
)

type commentLoadMoreBox struct {
	visible  bool
	y        int
	colStart int
	colEnd   int
}

func (b commentLoadMoreBox) hit(x, y int) bool {
	return b.visible && y == b.y && x >= b.colStart && x < b.colEnd
}

type commentPanel struct {
	netease     *Netease
	fetchPageFn func(songID int64, offset int, beforeTime int64) (structs.CommentPage, error)

	mu             sync.Mutex
	loadedSongID   int64
	fetchingSongID int64
	comments       []structs.Comment
	total          *int64
	hasMore        bool
	nextOffset     int
	loadingMore    bool
	fetchFailed    bool

	scrollOffset  int
	lastTotalRows int
	lastViewportH int
	atBottom      bool
}

func newCommentPanel(netease *Netease) *commentPanel {
	return &commentPanel{
		netease:     netease,
		fetchPageFn: defaultFetchSongCommentsPage,
	}
}

func defaultFetchSongCommentsPage(songID int64, offset int, beforeTime int64) (structs.CommentPage, error) {
	svc := &service.CommentMusicService{
		ID:     strconv.FormatInt(songID, 10),
		Limit:  commentFetchLimit,
		Offset: strconv.Itoa(offset),
		Before: strconv.FormatInt(beforeTime, 10),
	}
	code, resp := svc.CommentMusic()
	if code != 200 {
		return structs.CommentPage{}, fmt.Errorf("comment api returned code %.0f", code)
	}
	return structs.NewCommentPageFromJson(resp, offset == 0)
}

type commentSnapshot struct {
	comments    []structs.Comment
	loading     bool
	loadingMore bool
	hasMore     bool
	failed      bool
}

func (cp *commentPanel) ensureSongLoaded(songID int64) commentSnapshot {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	if songID <= 0 {
		if cp.loadedSongID != 0 {
			cp.loadedSongID = 0
			cp.comments = nil
			cp.total = nil
			cp.hasMore = false
			cp.nextOffset = 0
			cp.loadingMore = false
			cp.fetchFailed = false
			cp.scrollOffset = 0
		}
		return commentSnapshot{}
	}

	cp.requestSongLocked(songID)
	if cp.loadedSongID == songID {
		out := make([]structs.Comment, len(cp.comments))
		copy(out, cp.comments)
		return commentSnapshot{
			comments:    out,
			loadingMore: cp.loadingMore,
			hasMore:     cp.hasMore,
			failed:      cp.fetchFailed,
		}
	}

	return commentSnapshot{loading: true}
}

func (cp *commentPanel) totalForSong(songID int64) *int64 {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	cp.requestSongLocked(songID)
	return cp.total
}

func (cp *commentPanel) requestSongLocked(songID int64) {
	if cp.loadedSongID == songID || cp.fetchingSongID == songID {
		return
	}

	cp.fetchingSongID = songID
	cp.loadedSongID = 0
	cp.comments = nil
	cp.total = nil
	cp.hasMore = false
	cp.nextOffset = 0
	cp.loadingMore = false
	cp.fetchFailed = false
	cp.scrollOffset = 0
	cp.lastTotalRows = 0
	cp.lastViewportH = 0
	cp.atBottom = false

	if cp.netease != nil && cp.netease.coverRenderer != nil {
		cp.netease.coverRenderer.ClearAvatarGrid()
	}

	fetch := cp.fetchPageFn
	if fetch == nil {
		fetch = defaultFetchSongCommentsPage
	}
	go func(id int64) {
		page, err := fetch(id, 0, 0)

		cp.mu.Lock()
		stillCurrent := cp.fetchingSongID == id
		if stillCurrent {
			cp.fetchingSongID = 0
			cp.loadedSongID = id
			cp.fetchFailed = err != nil
			if err == nil {
				cp.comments = page.Comments
				cp.total = page.Total
				cp.hasMore = page.HasMore
				cp.nextOffset = commentFetchPage
			} else {
				cp.comments = nil
				cp.hasMore = false
			}
		}
		cp.mu.Unlock()

		if stillCurrent && cp.netease != nil && cp.netease.App != nil {
			cp.netease.Rerender(false)
		}
	}(songID)
}

func (cp *commentPanel) loadMore() bool {
	cp.mu.Lock()
	if cp.loadedSongID <= 0 || cp.fetchingSongID != 0 || cp.loadingMore || !cp.hasMore {
		cp.mu.Unlock()
		return false
	}
	songID := cp.loadedSongID
	offset := cp.nextOffset
	if offset <= 0 {
		offset = commentFetchPage
	}
	cp.loadingMore = true
	fetch := cp.fetchPageFn
	if fetch == nil {
		fetch = defaultFetchSongCommentsPage
	}
	cp.mu.Unlock()

	go func(id int64, off int) {
		page, err := fetch(id, off, 0)

		cp.mu.Lock()
		stillCurrent := cp.loadedSongID == id
		if stillCurrent {
			cp.loadingMore = false
			if err == nil {
				seen := make(map[int64]struct{}, len(cp.comments))
				for _, existing := range cp.comments {
					if existing.CommentId != 0 {
						seen[existing.CommentId] = struct{}{}
					}
				}
				for _, next := range page.Comments {
					if next.CommentId != 0 {
						if _, dup := seen[next.CommentId]; dup {
							continue
						}
						seen[next.CommentId] = struct{}{}
					}
					cp.comments = append(cp.comments, next)
				}
				cp.hasMore = page.HasMore
				cp.nextOffset = off + commentFetchPage
			}
		}
		cp.mu.Unlock()

		if stillCurrent && cp.netease != nil && cp.netease.App != nil {
			cp.netease.Rerender(false)
		}
	}(songID, offset)

	return true
}

func (cp *commentPanel) scrollBy(delta int) bool {
	cp.mu.Lock()
	defer cp.mu.Unlock()

	maxScroll := max(0, cp.lastTotalRows-cp.lastViewportH)
	next := cp.scrollOffset + delta
	if next < 0 {
		next = 0
	}
	if next > maxScroll {
		next = maxScroll
	}
	if next == cp.scrollOffset {
		return false
	}
	cp.scrollOffset = next
	cp.atBottom = cp.scrollOffset >= maxScroll
	return true
}

func (cp *commentPanel) scrollPage(dir int) bool {
	cp.mu.Lock()
	step := max(1, cp.lastViewportH-1)
	cp.mu.Unlock()
	return cp.scrollBy(dir * step)
}

func (cp *commentPanel) canLoadMoreAtBottom() bool {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	return cp.atBottom && cp.hasMore && !cp.loadingMore
}

func (cp *commentPanel) renderLines(a *model.App, song structs.Song, startCol, availWidth, maxRows int, loadMoreHovered bool) ([]string, commentLoadMoreBox) {
	if availWidth < commentAvatarCols+commentAvatarGap+8 || maxRows < commentAvatarRows {
		return nil, commentLoadMoreBox{}
	}

	padPrefix := strings.Repeat(" ", startCol)
	mutedColor := commentMutedColor()
	if song.Id <= 0 {
		return []string{padPrefix + styleLyricText(runewidth.Truncate("本地曲目暂无评论", availWidth, "..."), mutedColor)}, commentLoadMoreBox{}
	}

	snap := cp.ensureSongLoaded(song.Id)
	if snap.loading {
		return []string{padPrefix + styleLyricText(runewidth.Truncate("精彩评论 加载中...", availWidth, "..."), mutedColor)}, commentLoadMoreBox{}
	}
	if snap.failed || len(snap.comments) == 0 {
		return []string{padPrefix + styleLyricText(runewidth.Truncate("暂无精彩评论", availWidth, "..."), mutedColor)}, commentLoadMoreBox{}
	}

	var header []string
	viewportH := maxRows
	if maxRows >= commentAvatarRows+2 {
		header = append(header, padPrefix+styleLyricText(runewidth.Truncate("精彩评论", availWidth, "..."), mutedColor), "")
		viewportH = maxRows - len(header)
	}

	primary := util.GetPrimaryColor()
	bodyColor := commentBodyColor()
	dividerColor := commentDividerColor()
	dividerLine := padPrefix + styleLyricText(strings.Repeat("─", availWidth), dividerColor)

	textWidth := max(8, availWidth-commentAvatarCols-commentAvatarGap)
	textGap := strings.Repeat(" ", commentAvatarGap)
	avatarBlank := strings.Repeat(" ", commentAvatarCols)

	var allRows []string
	for i, c := range snap.comments {
		if i > 0 {
			allRows = append(allRows, dividerLine)
		}

		avatarRows := cp.avatarRows(a, c.User.AvatarUrl, mutedColor)
		userName := strings.TrimSpace(c.User.Nickname)
		if userName == "" {
			userName = "网易云用户"
		}
		metaText := formatCommentMeta(c.TimeStr, c.LikedCount)
		metaWidth := runewidth.StringWidth(metaText)

		var headerLine string
		if textWidth > metaWidth+4 {
			userText := runewidth.Truncate(userName, textWidth-metaWidth-2, "...")
			gapCols := max(1, textWidth-runewidth.StringWidth(userText)-metaWidth)
			headerLine = styleLyricText(userText, primary) +
				styleLyricText(strings.Repeat(" ", gapCols), mutedColor) +
				styleLyricText(metaText, mutedColor)
		} else {
			headerLine = styleLyricText(runewidth.Truncate(userName, textWidth, "..."), primary)
		}

		wrappedBody := wrapCommentLines(c.Content, textWidth)
		if len(wrappedBody) == 0 {
			wrappedBody = []string{" "}
		}

		panelRows := max(commentAvatarRows, 1+len(wrappedBody))
		for rowIdx := range panelRows {
			leftPart := avatarBlank
			if rowIdx < commentAvatarRows {
				leftPart = avatarRows[rowIdx]
			}
			var rightPart string
			if rowIdx == 0 {
				rightPart = headerLine
			} else if bodyIdx := rowIdx - 1; bodyIdx < len(wrappedBody) {
				rightPart = styleLyricText(wrappedBody[bodyIdx], bodyColor)
			}
			if rightPart == "" {
				allRows = append(allRows, padPrefix+leftPart)
			} else {
				allRows = append(allRows, padPrefix+leftPart+textGap+rightPart)
			}
		}
	}

	loadMoreRowIdx := -1
	var loadMoreColStart, loadMoreColEnd int
	if snap.hasMore || snap.loadingMore {
		allRows = append(allRows, dividerLine)
		btnLabel := " 加载更多 "
		if snap.loadingMore {
			btnLabel = " 正在加载更多... "
		}
		btnText := "[" + btnLabel + "]"
		btnW := runewidth.StringWidth(btnText)
		if btnW > availWidth {
			btnText = runewidth.Truncate(btnText, availWidth, "...")
			btnW = runewidth.StringWidth(btnText)
		}
		leftOffset := max(0, (availWidth-btnW)/2)
		var styledBtn string
		if snap.loadingMore {
			styledBtn = styleLyricText(btnText, mutedColor)
		} else if loadMoreHovered {
			styledBtn = util.SetFgBgStyle(btnText, commentButtonHoverFg(), primary)
		} else {
			styledBtn = styleLyricText(btnText, primary)
		}
		loadMoreRowIdx = len(allRows)
		loadMoreColStart = startCol + leftOffset
		loadMoreColEnd = loadMoreColStart + btnW
		allRows = append(allRows, padPrefix+strings.Repeat(" ", leftOffset)+styledBtn)
	}

	cp.mu.Lock()
	maxScroll := max(0, len(allRows)-viewportH)
	if cp.scrollOffset > maxScroll {
		cp.scrollOffset = maxScroll
	}
	if cp.scrollOffset < 0 {
		cp.scrollOffset = 0
	}
	scrollOffset := cp.scrollOffset
	cp.lastTotalRows = len(allRows)
	cp.lastViewportH = viewportH
	cp.atBottom = scrollOffset >= maxScroll
	cp.mu.Unlock()

	endIdx := min(len(allRows), scrollOffset+viewportH)
	visible := allRows[scrollOffset:endIdx]

	out := make([]string, 0, len(header)+len(visible))
	out = append(out, header...)
	out = append(out, visible...)

	var box commentLoadMoreBox
	if loadMoreRowIdx >= scrollOffset && loadMoreRowIdx < endIdx && !snap.loadingMore {
		box = commentLoadMoreBox{
			visible:  true,
			y:        len(header) + (loadMoreRowIdx - scrollOffset),
			colStart: loadMoreColStart,
			colEnd:   loadMoreColEnd,
		}
	}
	return out, box
}

func (cp *commentPanel) avatarRows(a *model.App, avatarURL string, borderColor color.Color) [commentAvatarRows]string {
	if avatarURL != "" && cp.netease != nil && cp.netease.coverRenderer != nil {
		if rows, ok := cp.netease.coverRenderer.PrepareGridAvatar(a, avatarURL, commentAvatarCols, commentAvatarRows); ok && len(rows) == commentAvatarRows {
			return [commentAvatarRows]string{rows[0], rows[1], rows[2]}
		}
	}
	return [commentAvatarRows]string{
		styleLyricText("╭────╮", borderColor),
		styleLyricText("│    │", borderColor),
		styleLyricText("╰────╯", borderColor),
	}
}

func commentMutedColor() color.Color {
	styleSet := style.CurrentStyleSet()
	if fg := styleSet.Muted.GetForeground(); fg != nil {
		if _, noColor := fg.(lipgloss.NoColor); !noColor {
			return fg
		}
	}
	return lyricInactiveColor()
}

func commentBodyColor() color.Color {
	styleSet := style.CurrentStyleSet()
	if fg := styleSet.MenuItem.GetForeground(); fg != nil {
		if _, noColor := fg.(lipgloss.NoColor); !noColor {
			return fg
		}
	}
	if style.HasDarkBackground() {
		return lipgloss.Color("#E0E0E0")
	}
	return lipgloss.Color("#262626")
}

func commentDividerColor() color.Color {
	styleSet := style.CurrentStyleSet()
	if fg := styleSet.Border.GetBorderTopForeground(); fg != nil {
		if _, noColor := fg.(lipgloss.NoColor); !noColor {
			return fg
		}
	}
	if style.HasDarkBackground() {
		return lipgloss.Color("#3D3D3D")
	}
	return lipgloss.Color("#CCCCCC")
}

func commentButtonHoverFg() color.Color {
	if style.HasDarkBackground() {
		return lipgloss.Color("#1E1E1E")
	}
	return lipgloss.Color("#FFFFFF")
}

func formatCommentMeta(timeStr string, likedCount int64) string {
	likes := formatLikedCount(likedCount)
	if timeStr != "" {
		return fmt.Sprintf("%s  ♥ %s", timeStr, likes)
	}
	return fmt.Sprintf("♥ %s", likes)
}

func formatLikedCount(n int64) string {
	if n >= 10000 {
		return fmt.Sprintf("%.1fw", float64(n)/10000)
	}
	if n < 0 {
		n = 0
	}
	return strconv.FormatInt(n, 10)
}

func wrapCommentLines(raw string, maxWidth int) []string {
	if maxWidth <= 0 {
		return nil
	}
	normalized := strings.NewReplacer("\r\n", "\n", "\r", "\n", "\t", " ").Replace(strings.TrimSpace(raw))
	if normalized == "" {
		return nil
	}
	paragraphs := strings.Split(normalized, "\n")
	var out []string
	for _, para := range paragraphs {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		var (
			line strings.Builder
			w    int
		)
		for _, r := range para {
			rw := runewidth.RuneWidth(r)
			if rw <= 0 {
				rw = 1
			}
			if w > 0 && w+rw > maxWidth {
				out = append(out, line.String())
				line.Reset()
				w = 0
				if r == ' ' {
					continue
				}
			}
			line.WriteRune(r)
			w += rw
		}
		if line.Len() > 0 {
			out = append(out, line.String())
		}
	}
	return out
}

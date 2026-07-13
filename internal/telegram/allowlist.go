package telegram

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// AllowedUsers contains stable numeric Telegram user IDs that may use the bot.
type AllowedUsers struct {
	ids map[int64]struct{}
}

// LoadAllowedUsers reads one positive numeric Telegram user ID per line.
func LoadAllowedUsers(path string) (*AllowedUsers, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("allowed Telegram users file path is required")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open allowed Telegram users file: %w", err)
	}
	defer file.Close()

	allowed := &AllowedUsers{ids: make(map[int64]struct{})}
	scanner := bufio.NewScanner(file)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		if before, _, ok := strings.Cut(line, "#"); ok {
			line = strings.TrimSpace(before)
		}
		if line == "" {
			continue
		}
		id, err := strconv.ParseInt(line, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("invalid Telegram user ID on line %d", lineNumber)
		}
		allowed.ids[id] = struct{}{}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read allowed Telegram users file: %w", err)
	}
	if len(allowed.ids) == 0 {
		return nil, fmt.Errorf("allowed Telegram users file contains no user IDs")
	}
	return allowed, nil
}

// Allows reports whether id is explicitly allowlisted.
func (a *AllowedUsers) Allows(id int64) bool {
	if a == nil {
		return false
	}
	_, ok := a.ids[id]
	return ok
}

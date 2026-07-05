package whatsapp

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"unicode"
)

// AllowedPhones contains normalized international phone numbers that may use the bot.
type AllowedPhones struct {
	phones map[string]struct{}
}

// LoadAllowedPhones reads one allowed phone number per line from path.
func LoadAllowedPhones(path string) (*AllowedPhones, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("allowed phones file path is required")
	}

	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open allowed phones file: %w", err)
	}
	defer file.Close()

	allowed := &AllowedPhones{phones: make(map[string]struct{})}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if before, _, ok := strings.Cut(line, "#"); ok {
			line = strings.TrimSpace(before)
		}
		phone := normalizePhone(line)
		if phone == "" {
			continue
		}
		allowed.phones[phone] = struct{}{}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read allowed phones file: %w", err)
	}
	if len(allowed.phones) == 0 {
		return nil, fmt.Errorf("allowed phones file contains no valid phone numbers")
	}
	return allowed, nil
}

// Contains reports whether phone is in the allowlist after normalization.
func (a *AllowedPhones) Contains(phone string) bool {
	if a == nil {
		return false
	}
	_, ok := a.phones[normalizePhone(phone)]
	return ok
}

func normalizePhone(value string) string {
	var builder strings.Builder
	for _, r := range value {
		if unicode.IsDigit(r) {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

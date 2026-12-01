package util

import (
	"log/slog"

	"github.com/pkoukk/tiktoken-go"
)

func CountToken(input string) int {
	encoding := "gpt-3.5-turbo"
	tkm, err := tiktoken.EncodingForModel(encoding)
	if err != nil {
		slog.Warn("tiktoken.EncodingForModel error", "error", err)
		return 0
	}
	token := tkm.Encode(input, nil, nil)
	return len(token)
}

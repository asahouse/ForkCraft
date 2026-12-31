package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"forkcraft/backend/internal/billing"
)

const (
	maxBatchCount   = 100000
	maxBatchTagLen  = 64
	defaultCredits  = 1000
	insertSQLFormat = "INSERT INTO redeem_codes (code_hash, credits, batch_tag) VALUES ('%s', %d, '%s') ON CONFLICT (code_hash) DO NOTHING;"
)

func main() {
	count := flag.Int("count", 1, "number of redeem codes to generate")
	credits := flag.Int("credits", defaultCredits, "credits granted per code")
	batch := flag.String("batch", "", "batch tag (default: UTC timestamp)")
	flag.Parse()

	if *count < 1 || *count > maxBatchCount {
		fmt.Fprintf(os.Stderr, "count must be between 1 and %d\n", maxBatchCount)
		os.Exit(1)
	}
	if *credits <= 0 {
		fmt.Fprintln(os.Stderr, "credits must be a positive integer")
		os.Exit(1)
	}

	batchTag := strings.TrimSpace(*batch)
	if batchTag == "" {
		batchTag = "batch-" + time.Now().UTC().Format("20060102-150405")
	}
	if len(batchTag) > maxBatchTagLen {
		fmt.Fprintf(os.Stderr, "batch tag must be at most %d characters\n", maxBatchTagLen)
		os.Exit(1)
	}
	escapedBatch := strings.ReplaceAll(batchTag, "'", "''")

	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()

	fmt.Fprintf(out, "-- ForkCraft redeem codes batch=%s count=%d credits=%d\n", batchTag, *count, *credits)
	fmt.Fprintln(out, "-- plaintext_code<TAB>INSERT SQL; only the SHA-256 hash is stored in redeem_codes")
	for i := 0; i < *count; i++ {
		code, err := billing.GenerateCode()
		if err != nil {
			fmt.Fprintln(os.Stderr, "failed to generate secure code")
			os.Exit(1)
		}
		hash := billing.HashCode(code)
		fmt.Fprintf(out, "%s\t%s\n", code, fmt.Sprintf(insertSQLFormat, hash, *credits, escapedBatch))
	}
}

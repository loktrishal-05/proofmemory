package ledger

import "bytes"

// BeforeReplacement returns this repository's ledger as it was before
// PM-4f3ded38e823f97f replaced the first error rule on 2 January 2027. The
// saved demo, shop evaluation and context replay were all recorded with the
// earlier rule, so their reruns read the ledger from that time.
func BeforeReplacement(data []byte) []byte {
	at := bytes.Index(data, []byte("PM-4f3ded38e823f97f"))
	if at < 0 {
		return data
	}
	return data[:bytes.LastIndexByte(data[:at], '\n')+1]
}

# Bug Lessons

## 2026-09-20 — Transaction response schema drift

- **Affected area:** `pkg/stake/transaction.go` transaction response models
- **Symptom signature:** `nyse.transactions.list` failed on `feeBase: 0.0` with `cannot unmarshal number 0.0 ... into Go struct field ... feeBase of type int`; `asx.transactions.list` failed when `contractNoteNumbers` contained strings.
- **Root cause:** Stake's undocumented transaction APIs changed response field encodings while the client used rigid integer types.
- **Resolution:** Decode NYSE fee and amount fields as `FlexibleFloat64` and `contractNoteNumbers` as `[]FlexibleString`.
- **Regression signal:** `go test ./pkg/stake -run TestTransactionsDecodeLiveSchemaDrift -count=1`
- **Prevention rule:** Add a decoding regression fixture whenever a live Stake endpoint exposes a new scalar or identifier encoding; prefer existing flexible scalar types for undocumented API fields that vary by record.

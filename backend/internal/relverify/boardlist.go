package relverify

// The signature of a board profile list (ADR 0026). The owner signs the line
// "board-list <number> <sha256 of boards.json>" with a key of the scope apps,
// the key of the lists that travel apart from releases; the first word keeps a
// signature of an app list from being used here and the other way round.

// BoardListLine is the exact bytes that are signed, ended by a line feed.
func BoardListLine(number int64, listSHA256 string) []byte {
	return []byte("board-list " + decimal(number) + " " + listSHA256 + "\n")
}

// VerifyBoardList checks the signature of a board profile list.
func VerifyBoardList(number int64, list, sigFile []byte, keys *KeyList) error {
	if keys == nil || number < 1 || number > maxSetNumber || len(list) == 0 || len(sigFile) == 0 {
		return fail(CodeSignatureInvalid, "the board list is not signed")
	}
	k, err := keys.Lookup(sigFile, ScopeApps)
	if err != nil {
		return err
	}
	payload, err := parseSignatureFile(sigFile)
	if err != nil {
		return err
	}
	return verifyPayload(BoardListLine(number, SumHex(list)), payload, k)
}

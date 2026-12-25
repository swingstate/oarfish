package relverify

// The signature of the app list (ADR 0023 A2). The owner signs the line
// "app-list <number> <sha256 of apps.json>" with a key of the scope apps; the
// first word keeps a signature from being used for anything else.

// ScopeApps keys sign the line of an app list.
const ScopeApps = "apps"

// AppListLine is the exact bytes the apps key signs, ended by a line feed.
func AppListLine(number int64, listSHA256 string) []byte {
	return []byte("app-list " + decimal(number) + " " + listSHA256 + "\n")
}

// VerifyAppList checks the signature of an app list: the key that signed
// sigFile is in the key list with the scope apps and not revoked, and the
// signature verifies over AppListLine of number and the digest of list. The
// number must be the one the list itself names; the caller reads it from the
// parsed list and applies "no way back".
func VerifyAppList(number int64, list, sigFile []byte, keys *KeyList) error {
	if number < 1 || number > maxSetNumber || len(list) == 0 || len(sigFile) == 0 {
		return fail(CodeSignatureInvalid, "the app list is not signed")
	}
	k, err := keys.Lookup(sigFile, ScopeApps)
	if err != nil {
		return err
	}
	payload, err := parseSignatureFile(sigFile)
	if err != nil {
		return err
	}
	return verifyPayload(AppListLine(number, SumHex(list)), payload, k)
}

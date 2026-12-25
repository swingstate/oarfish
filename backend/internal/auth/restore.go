package auth

import "context"

// Taking over the account of a backup (ADR 0022, Q1): the person types the
// password of that account once and their current one; the change then runs
// the way of a password change, with the name of the backup.

// VerifyBackupPassword says whether password is the one of an account read
// from a backup.
func (m *Manager) VerifyBackupPassword(ctx context.Context, acc *Account, password string) (bool, error) {
	ok, _, err := m.hasher.Verify(withPriority(ctx, prioSession), acc.PasswordHash, password)
	if err != nil {
		return false, ErrUnavailable
	}
	return ok, nil
}

// AdoptAccount gives the administrator the name and the password of acc.
// password must have been verified against acc.
func (m *Manager) AdoptAccount(ctx context.Context, s *Session, current, password string, acc *Account, root RootStep) error {
	if err := ValidateUsername(acc.Username); err != nil {
		return err
	}
	return m.changeAccount(ctx, s, current, password, acc.Username, root)
}

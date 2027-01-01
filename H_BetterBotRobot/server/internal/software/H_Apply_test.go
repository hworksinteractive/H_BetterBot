package software

import "context"

// The tests' ways into an install.

// installUnsigned is installAs for a build no signed release names a version for.
func (u *Installer) installUnsigned(bin, webTarGz []byte) error {
	return u.installAs(bin, webTarGz, "")
}

// applyLatest is StartApply that waits until the build is in.
func (u *Installer) applyLatest(ctx context.Context) error {
	if err := u.begin(); err != nil {
		return err
	}
	return u.apply(ctx)
}

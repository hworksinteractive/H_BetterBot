// Package access keeps the robot's one admin password: a bcrypt hash in a small
// JSON file next to the program. Sign-ins then carry a token signed by the
// server (see httpapi), so nothing else about a session is stored.
package access

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"

	"golang.org/x/crypto/bcrypt"

	"github.com/hworksinteractive/H_BetterBot/H_BetterBotRobot/server/internal/safefile"
)

// ShortestPassword is the shortest password the robot accepts.
const ShortestPassword = 8

// The words of these errors reach the apps; the Windows app looks for
// "already configured" to tell the user to sign in instead.
var (
	ErrAlreadySet    = errors.New("already configured")
	ErrWrongPassword = errors.New("current password is incorrect")
	ErrTooShort      = fmt.Errorf("password must be at least %d characters", ShortestPassword)
)

// Admin is the password file and the hash read from it.
type Admin struct {
	file string

	mu     sync.RWMutex
	hashed []byte // the bcrypt hash, empty until the first password is set
}

// passwordFile is the file's layout. The key name stays as it is, so a robot
// that already has a password keeps it across updates.
type passwordFile struct {
	Hash string `json:"password_hash"`
}

// Load reads the password file. A missing file means no password yet.
func Load(file string) (*Admin, error) {
	s := &Admin{file: file}
	raw, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var pf passwordFile
	if err := json.Unmarshal(raw, &pf); err != nil {
		return nil, fmt.Errorf("read %s: %w", file, err)
	}
	s.hashed = []byte(pf.Hash)
	return s, nil
}

// HasPassword reports whether a password has been set.
func (s *Admin) HasPassword() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.hashed) > 0
}

// Stamp is a short mark of the password in use ("" without one). Every token carries it, so a new password ends
// the sign-ins made with the old one.
func (s *Admin) Stamp() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.hashed) == 0 {
		return ""
	}
	sum := sha256.Sum256(s.hashed)
	return hex.EncodeToString(sum[:8])
}

// SetFirst sets the first password. Once one exists it refuses, so the open setup
// route can never replace the owner's password.
func (s *Admin) SetFirst(password string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.hashed) > 0 {
		return ErrAlreadySet
	}
	return s.save(password)
}

// IsPassword reports whether password is the robot's password. The slow bcrypt
// compare runs outside the lock.
func (s *Admin) IsPassword(password string) bool {
	s.mu.RLock()
	hashed := s.hashed
	s.mu.RUnlock()
	return matches(hashed, password)
}

// Change replaces the password when current is right. The check and the change
// happen under one lock, so two changes at once can't cross.
func (s *Admin) Change(current, next string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !matches(s.hashed, current) {
		return ErrWrongPassword
	}
	return s.save(next)
}

// matches says whether password fits hashed; with no hash nothing does.
func matches(hashed []byte, password string) bool {
	return len(hashed) > 0 && bcrypt.CompareHashAndPassword(hashed, []byte(password)) == nil
}

// save hashes password and writes the file whole or not at all. s.mu is held.
func (s *Admin) save(password string) error {
	if len(password) < ShortestPassword {
		return ErrTooShort
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(passwordFile{Hash: string(hashed)}, "", "  ")
	if err != nil {
		return err
	}
	if err := safefile.Write(s.file, raw, 0o600); err != nil {
		return err
	}
	s.hashed = hashed
	return nil
}

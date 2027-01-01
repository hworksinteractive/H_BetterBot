package httpapi

import (
	"sync"
	"time"

	"github.com/go-fuego/fuego"
)

// InUse is who has the camera or the controls right now. Each takes one person at a time.
type InUse struct {
	Camera  *User `json:"camera,omitempty"`  // absent = nobody is watching
	Driving *User `json:"driving,omitempty"` // absent = nobody is driving
}

// User is one of them: from where and since when. The robot knows no names.
type User struct {
	Away  bool      `json:"away"`
	Since time.Time `json:"since"`
}

type users struct {
	mu              sync.Mutex
	camera, driving *User
}

var using users

func (u *users) set(part **User, away bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	*part = &User{Away: away, Since: time.Now()}
}

func (u *users) clear(part **User) {
	u.mu.Lock()
	defer u.mu.Unlock()
	*part = nil
}

func (u *users) now() InUse {
	u.mu.Lock()
	defer u.mu.Unlock()
	return InUse{Camera: u.camera, Driving: u.driving}
}

func (rt routes) inUse(api *fuego.Server) {
	fuego.Get(api, "/home/in-use", noBody(func() (InUse, error) { return using.now(), nil }), fuego.OptionOperationID("getInUse"))
}

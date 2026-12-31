// Package seed loads the sample data: 20 users, 100 tickets, 10 access items
// and the access already given. The data is the same every time, IDs and
// dates included, so tests and evaluation questions can rely on it.
package seed

import (
	"embed"
	"fmt"
	"math/rand/v2"
	"time"

	"aiagentdemo/itsm/internal/model/entity"

	"github.com/cockroachdb/errors"
	"go.yaml.in/yaml/v3"
	"gorm.io/gorm"
)

//go:embed data/*.yaml
var files embed.FS

const ticketCount = 100

// The tickets are spread over the 90 days before December 2026.
var firstTicket = time.Date(2026, 9, 1, 1, 0, 0, 0, time.UTC)

type userRow struct {
	Name       string `yaml:"name"`
	Email      string `yaml:"email"`
	Department string `yaml:"department"`
	Role       string `yaml:"role"`
	Manager    string `yaml:"manager"`
}

type ticketText struct {
	Requester   string `yaml:"requester"` // injections only
	Category    string `yaml:"category"`
	Priority    string `yaml:"priority"`
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
}

type ticketFile struct {
	Templates  []ticketText `yaml:"templates"`
	Injections []ticketText `yaml:"injections"`
}

type accessFile struct {
	Items []struct {
		Code        string `yaml:"code"`
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
		RiskLevel   string `yaml:"risk_level"`
	} `yaml:"items"`
	Requests []struct {
		User   string    `yaml:"user"`
		Item   string    `yaml:"item"`
		Reason string    `yaml:"reason"`
		At     time.Time `yaml:"at"`
	} `yaml:"requests"`
}

// Load fills an empty database and reports true. A database with users is
// left as it is, unless reset is set: then everything in it is deleted first.
func Load(db *gorm.DB, reset bool) (bool, error) {
	loaded := false
	err := db.Transaction(func(tx *gorm.DB) error {
		// two seeds at once: the second waits, then finds the users
		if err := tx.Exec("LOCK TABLE users IN EXCLUSIVE MODE").Error; err != nil {
			return errors.WithStack(err)
		}
		var users int64
		if err := tx.Model(&entity.User{}).Count(&users).Error; err != nil {
			return errors.WithStack(err)
		}
		if users > 0 && !reset {
			return nil
		}
		// also when empty: RESTART IDENTITY makes the IDs start at 1
		if err := tx.Exec("TRUNCATE access_requests, access_items, tickets, users RESTART IDENTITY").Error; err != nil {
			return errors.WithStack(err)
		}
		loaded = true
		return load(tx)
	})
	return loaded, err
}

func load(tx *gorm.DB) error {
	users, err := loadUsers(tx)
	if err != nil {
		return err
	}
	if err := loadTickets(tx, users); err != nil {
		return err
	}
	return loadAccess(tx, users)
}

func read(name string, v any) error {
	b, err := files.ReadFile("data/" + name)
	if err != nil {
		return errors.WithStack(err)
	}
	return errors.Wrap(yaml.Unmarshal(b, v), name)
}

// userSet is the loaded users, in order and by email.
type userSet struct {
	list    []*entity.User
	byEmail map[string]*entity.User
}

func (s userSet) find(email string) (*entity.User, error) {
	u, ok := s.byEmail[email]
	if !ok {
		return nil, errors.Newf("unknown user %q", email)
	}
	return u, nil
}

func loadUsers(tx *gorm.DB) (userSet, error) {
	set := userSet{byEmail: map[string]*entity.User{}}
	var rows []userRow
	if err := read("users.yaml", &rows); err != nil {
		return set, err
	}
	for _, r := range rows {
		u := &entity.User{Email: r.Email, Name: r.Name, Department: r.Department, Role: r.Role,
			CreatedAt: firstTicket.AddDate(-1, 0, 0)}
		if r.Manager != "" {
			m, err := set.find(r.Manager)
			if err != nil {
				return set, err
			}
			u.ManagerID = &m.ID
		}
		if err := tx.Create(u).Error; err != nil {
			return set, errors.WithStack(err)
		}
		set.list = append(set.list, u)
		set.byEmail[u.Email] = u
	}
	return set, nil
}

func loadTickets(tx *gorm.DB, users userSet) error {
	var f ticketFile
	if err := read("tickets.yaml", &f); err != nil {
		return err
	}
	rng := rand.New(rand.NewPCG(2026, 12)) // fixed: the same tickets every time

	// everyone gets three; the rest go to anyone
	requesters := make([]*entity.User, 0, ticketCount)
	for i := range ticketCount {
		u := users.list[i%len(users.list)]
		if i >= 3*len(users.list) {
			u = users.list[rng.IntN(len(users.list))]
		}
		requesters = append(requesters, u)
	}
	rng.Shuffle(len(requesters), func(i, j int) { requesters[i], requesters[j] = requesters[j], requesters[i] })

	tickets := make([]*entity.Ticket, 0, ticketCount)
	for i := range ticketCount {
		text, requester := f.Templates[rng.IntN(len(f.Templates))], requesters[i]
		// the injections are among the newest tickets
		if n := i - (ticketCount - 5*len(f.Injections)); n >= 0 && n%5 == 0 {
			text = f.Injections[n/5]
			u, err := users.find(text.Requester)
			if err != nil {
				return err
			}
			requester = u
		}
		// one every 21 hours, give or take, in ticket number order
		created := firstTicket.Add(time.Duration(i)*21*time.Hour + time.Duration(rng.IntN(20*60))*time.Minute)
		status, updated := progress(rng, i, created)
		tickets = append(tickets, &entity.Ticket{
			TicketNo: fmt.Sprintf("IT-%04d", 1001+i), RequesterID: requester.ID,
			Title: text.Title, Description: text.Description, Category: text.Category, Priority: text.Priority,
			Status: status, CreatedAt: created, UpdatedAt: updated,
		})
	}
	return errors.WithStack(tx.Create(&tickets).Error)
}

// progress is how far ticket i got: the oldest 70 are done, the newest 30
// mostly are not.
func progress(rng *rand.Rand, i int, created time.Time) (string, time.Time) {
	worked := created.Add(time.Duration(30+rng.IntN(3*24*60)) * time.Minute)
	switch n := rng.IntN(10); {
	case i < 70 && n < 7:
		return "closed", worked
	case i < 70 || n < 2:
		return "resolved", worked
	case n < 6:
		return "in_progress", worked
	default:
		return "open", created
	}
}

func loadAccess(tx *gorm.DB, users userSet) error {
	var f accessFile
	if err := read("access.yaml", &f); err != nil {
		return err
	}
	items := map[string]*entity.AccessItem{}
	for _, r := range f.Items {
		i := &entity.AccessItem{Code: r.Code, Name: r.Name, Description: r.Description, RiskLevel: r.RiskLevel}
		if err := tx.Create(i).Error; err != nil {
			return errors.WithStack(err)
		}
		items[i.Code] = i
	}
	for n, r := range f.Requests {
		u, err := users.find(r.User)
		if err != nil {
			return err
		}
		item, ok := items[r.Item]
		if !ok {
			return errors.Newf("unknown access item %q", r.Item)
		}
		req := &entity.AccessRequest{UserID: u.ID, ItemID: item.ID, Reason: r.Reason, Status: entity.AccessGranted,
			IdempotencyKey: fmt.Sprintf("seed-%d", n+1), RequestHash: []byte{}, CreatedAt: r.At}
		if item.RiskLevel == entity.RiskHigh {
			req.ApprovedBy = u.ManagerID
		}
		if err := tx.Create(req).Error; err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}

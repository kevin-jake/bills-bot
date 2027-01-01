package web

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/tracker"
)

// errCardUnknown answers a card that is not one of those offered, such as one renamed since.
var errCardUnknown = errors.New("that card is not on the list; pick another")

// billsPage is the standing list.
type billsPage struct {
	Sections []sectionRows
	// AllSections are those with no Bills too, in display order.
	AllSections []domain.Section
	Archived    []billRow
	// Error is why the change just asked for was refused, which only one to a Section can be.
	Error string
	// Typed is what the form for a new Section holds.
	Typed string
}

// LastSection is the index of the last of AllSections.
func (p billsPage) LastSection() int { return len(p.AllSections) - 1 }

type sectionRows struct {
	domain.Section
	Rows []billRow
}

type billRow struct {
	domain.Bill
	Badge badge
	// How says who pays the Bill, from where, and on which Due day.
	How string
}

func newBillRow(bill domain.Bill, logos logoURLs) billRow {
	due := bill.DueLabel()
	if due == "" {
		due = "no Due day"
	}
	return billRow{Bill: bill, Badge: newBadge(bill.ID, bill.Name, logos), How: payer(bill) + " · " + due}
}

// payer writes who pays a Bill and from where, or the card it is charged to.
func payer(bill domain.Bill) string {
	if bill.Channel == domain.ChargedToCard {
		return "Charged to " + bill.CardName
	}
	return accountName(bill.Channel)
}

func (s *server) bills(w http.ResponseWriter, r *http.Request) {
	s.showBills(w, r, nil)
}

// showBills renders the standing list. refused is why the change just asked for to a Section
// was not made, or nil.
func (s *server) showBills(w http.ResponseWriter, r *http.Request, refused error) {
	status := http.StatusOK
	if refused != nil {
		if status = mistake(refused); status == 0 {
			s.fail(w, r, refused)
			return
		}
	}
	page, err := s.newBillsPage()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if refused != nil {
		page.Error = sentence(refused)
		if r.URL.Path == "/sections" {
			page.Typed = r.PostFormValue("name")
		}
	}
	s.render(w, r, status, "bills", "Bills", page)
}

func (s *server) newBillsPage() (billsPage, error) {
	var page billsPage
	list, err := s.tracker.BillList()
	if err != nil {
		return page, err
	}
	all, err := s.tracker.AllBills()
	if err != nil {
		return page, err
	}
	if page.AllSections, err = s.tracker.Sections(); err != nil {
		return page, err
	}
	logos, err := s.logos.all()
	if err != nil {
		return page, err
	}

	for _, listed := range list {
		rows := make([]billRow, len(listed.Bills))
		for i, bill := range listed.Bills {
			rows[i] = newBillRow(bill, logos)
		}
		page.Sections = append(page.Sections, sectionRows{Section: listed.Section, Rows: rows})
	}
	for _, bill := range all {
		if bill.Archived {
			page.Archived = append(page.Archived, newBillRow(bill, logos))
		}
	}
	return page, nil
}

func (s *server) addSection(w http.ResponseWriter, r *http.Request) {
	section, err := s.tracker.AddSection(actorOf(r), r.PostFormValue("name"))
	if err != nil {
		s.showBills(w, r, err)
		return
	}
	backToSection(w, r, section)
}

func (s *server) moveSection(w http.ResponseWriter, r *http.Request) {
	to, err := domain.ParsePlacement(r.PostFormValue("to"))
	var change tracker.SectionChange
	if err == nil {
		change, err = s.tracker.ReorderSection(actorOf(r), r.PostFormValue("name"), to)
	}
	if err != nil {
		s.showBills(w, r, err)
		return
	}
	backToSection(w, r, change.Section)
}

func backToSection(w http.ResponseWriter, r *http.Request, section domain.Section) {
	http.Redirect(w, r, fmt.Sprintf("/bills#section-%d", section.ID), http.StatusSeeOther)
}

// billForm is a Bill as its form holds it.
type billForm struct {
	tracker.BillSpec
	// Day is the Due day as typed; BillSpec.DueDay is not read.
	Day string
}

// formOf fills the form with a Bill as it stands.
func formOf(bill domain.Bill, section string) billForm {
	form := billForm{BillSpec: tracker.BillSpec{
		Name:         bill.Name,
		Section:      section,
		Channel:      bill.Channel,
		CardName:     bill.CardName,
		CardLast4:    bill.CardLast4,
		DueNextMonth: bill.DueNextMonth,
		AutoDebited:  bill.AutoDebited,
	}}
	if bill.DueDay != 0 {
		form.Day = strconv.Itoa(bill.DueDay)
	}
	return form
}

// typedBill reads the form just sent, exactly as it was filled in.
func typedBill(r *http.Request) billForm {
	return billForm{
		BillSpec: tracker.BillSpec{
			Name:         r.PostFormValue("name"),
			Section:      r.PostFormValue("section"),
			Channel:      domain.Channel(r.PostFormValue("channel")),
			CardName:     r.PostFormValue("card"),
			CardLast4:    r.PostFormValue("last4"),
			DueNextMonth: r.PostFormValue("next-month") != "",
			AutoDebited:  r.PostFormValue("auto-debited") != "",
		},
		Day: r.PostFormValue("due-day"),
	}
}

// spec turns the form into what the tracker takes. cards are those a Bill may be charged to.
func (f billForm) spec(cards []string) (tracker.BillSpec, error) {
	spec := f.BillSpec
	if spec.Channel != domain.ChargedToCard {
		spec.CardName = ""
	} else if spec.CardName != "" && !slices.Contains(cards, spec.CardName) {
		return spec, errCardUnknown
	}
	if day := strings.TrimSpace(f.Day); day != "" {
		var err error
		if spec.DueDay, err = strconv.Atoi(day); err != nil || spec.DueDay == 0 {
			return spec, domain.ErrDueDayInvalid
		}
	}
	return spec, nil
}

// cardsFor lists the cards bill may be charged to: every active Bill with card digits but
// itself, and the card it is charged to now even when that is no longer one of them.
func cardsFor(bill domain.Bill, all []domain.Bill) []string {
	var cards []string
	for _, other := range all {
		if other.CardLast4 != "" && !other.Archived && other.ID != bill.ID {
			cards = append(cards, other.Name)
		}
	}
	if bill.CardName != "" && !slices.Contains(cards, bill.CardName) {
		cards = append(cards, bill.CardName)
	}
	return cards
}

// channelChoice is a Payment Channel as the form offers it.
type channelChoice struct {
	Channel domain.Channel
	Label   string
}

// billPage is one Bill with everything that can be done to it, or the form for a new one.
type billPage struct {
	// Bill is as it stands, and the zero Bill while it is being added.
	Bill  domain.Bill
	Badge badge
	Payer string
	// Error is why the change just asked for was refused.
	Error string

	Form     billForm
	Sections []domain.Section
	Channels []channelChoice
	Cards    []string

	// Section is the heading the Bill is under, and Place its place, from 1, among the Listed
	// Bills there.
	Section       string
	Place, Listed int
}

// pathBill reads the Bill's id out of the path.
func pathBill(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, tracker.ErrBillUnknown
	}
	return id, nil
}

// readBill reads the Bill in the path and every Bill there is. A path with no id, which is the
// form for a new Bill, reads the zero Bill.
func (s *server) readBill(r *http.Request) (domain.Bill, []domain.Bill, error) {
	all, err := s.tracker.AllBills()
	if err != nil || r.PathValue("id") == "" {
		return domain.Bill{}, all, err
	}
	id, err := pathBill(r)
	if err != nil {
		return domain.Bill{}, nil, err
	}
	for _, bill := range all {
		if bill.ID == id {
			return bill, all, nil
		}
	}
	return domain.Bill{}, nil, tracker.ErrBillUnknown
}

func (s *server) bill(w http.ResponseWriter, r *http.Request) {
	s.showBill(w, r, nil)
}

// showBill renders the page of the Bill in the path, or the form for a new one. refused is why
// the change just asked for was not made, or nil; what was typed then stays in the form.
func (s *server) showBill(w http.ResponseWriter, r *http.Request, refused error) {
	status := http.StatusOK
	if refused != nil {
		if status = mistake(refused); status == 0 {
			s.fail(w, r, refused)
			return
		}
	}
	page, err := s.newBillPage(r)
	if errors.Is(err, tracker.ErrBillUnknown) {
		s.message(w, r, http.StatusNotFound, "No such Bill", "That Bill is not on the list.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if refused != nil {
		page.Error = sentence(refused)
	}
	title := "Add a Bill"
	if page.Bill.ID != 0 {
		title = page.Bill.DisplayName()
	}
	s.render(w, r, status, "bill", title, page)
}

func (s *server) newBillPage(r *http.Request) (billPage, error) {
	bill, all, err := s.readBill(r)
	if err != nil {
		return billPage{}, err
	}
	logos, err := s.logos.all()
	if err != nil {
		return billPage{}, err
	}
	page := billPage{
		Bill:  bill,
		Badge: newBadge(bill.ID, bill.Name, logos),
		Payer: payer(bill),
		Cards: cardsFor(bill, all),
	}
	if page.Sections, err = s.tracker.Sections(); err != nil {
		return billPage{}, err
	}
	for _, section := range page.Sections {
		if section.ID == bill.SectionID {
			page.Section = section.Name
		}
	}
	for _, channel := range domain.Channels() {
		page.Channels = append(page.Channels, channelChoice{Channel: channel, Label: accountName(channel)})
	}
	for _, other := range all {
		if other.SectionID == bill.SectionID && !other.Archived {
			page.Listed++
			if other.ID == bill.ID {
				page.Place = page.Listed
			}
		}
	}

	page.Form = formOf(bill, page.Section)
	if _, ok := posted(r, "name"); ok {
		page.Form = typedBill(r)
	}
	return page, nil
}

func (s *server) addBill(w http.ResponseWriter, r *http.Request) {
	_, all, err := s.readBill(r)
	var spec tracker.BillSpec
	if err == nil {
		spec, err = typedBill(r).spec(cardsFor(domain.Bill{}, all))
	}
	var added domain.Bill
	if err == nil {
		added, err = s.tracker.AddBill(actorOf(r), spec)
	}
	if err != nil {
		s.showBill(w, r, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/bills#bill-%d", added.ID), http.StatusSeeOther)
}

// changeBill answers a form about the Bill in the path: it makes the change and goes to back,
// which takes the Bill's id, or shows the Bill's page again with why not.
func (s *server) changeBill(change func(r *http.Request, bill domain.Bill) error, back string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
		bill, _, err := s.readBill(r)
		if err == nil {
			err = change(r, bill)
		}
		if err != nil {
			s.showBill(w, r, err)
			return
		}
		http.Redirect(w, r, fmt.Sprintf(back, bill.ID), http.StatusSeeOther)
	}
}

func (s *server) editBill(r *http.Request, bill domain.Bill) error {
	_, all, err := s.readBill(r)
	if err != nil {
		return err
	}
	spec, err := typedBill(r).spec(cardsFor(bill, all))
	if err != nil {
		return err
	}
	_, err = s.tracker.EditBill(actorOf(r), bill.ID, spec)
	return err
}

func (s *server) moveBill(r *http.Request, bill domain.Bill) error {
	to, err := domain.ParsePlacement(r.PostFormValue("to"))
	if err != nil {
		return err
	}
	_, err = s.tracker.ReorderBill(actorOf(r), bill.ID, to)
	return err
}

func (s *server) archiveBill(r *http.Request, bill domain.Bill) error {
	_, err := s.tracker.ArchiveBill(actorOf(r), bill.ID)
	return err
}

func (s *server) restoreBill(r *http.Request, bill domain.Bill) error {
	_, err := s.tracker.RestoreBill(actorOf(r), bill.ID)
	return err
}

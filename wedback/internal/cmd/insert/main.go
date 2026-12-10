package insert

import (
	"context"
	"errors"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/parham-alvani/wedding/wedback/internal/cmd/app"
	"github.com/parham-alvani/wedding/wedback/internal/domain/model"
	"github.com/parham-alvani/wedding/wedback/internal/domain/service"
	"github.com/pterm/pterm"
	"github.com/urfave/cli/v3"
	"go.uber.org/fx"
)

// eventOptions lists the ceremonies, all selected by default: most guests are
// invited to everything, so the common case needs no keystrokes.
func eventOptions() []huh.Option[string] {
	events := model.AllEvents()
	options := make([]huh.Option[string], 0, len(events))

	for _, event := range events {
		options = append(options, huh.NewOption(string(event), string(event)).Selected(true))
	}

	return options
}

var (
	errAtLeastOneEvent         = errors.New("a guest must be invited to at least one ceremony")
	errPartnerLastNameRequired = errors.New("partner last name is required when first name is provided")
	errMustBeNumber            = errors.New("must be a number")
	errCannotBeNegative        = errors.New("cannot be negative")
)

// weddingTheme is the Charm theme in the wedding colors. Huh detects the
// terminal background and passes isDark.
func weddingTheme(isDark bool) *huh.Styles {
	t := huh.ThemeCharm(isDark)

	orange := lipgloss.Color("#FF8C00")

	t.Focused.Title = t.Focused.Title.Foreground(orange)
	t.Focused.FocusedButton = t.Focused.FocusedButton.Background(orange)
	t.Focused.SelectSelector = t.Focused.SelectSelector.Foreground(orange)
	t.Focused.SelectedOption = t.Focused.SelectedOption.Foreground(orange)
	t.Focused.SelectedPrefix = t.Focused.SelectedPrefix.Foreground(orange)
	t.Focused.TextInput.Cursor = t.Focused.TextInput.Cursor.Foreground(orange)
	t.Focused.NextIndicator = t.Focused.NextIndicator.Foreground(orange)
	t.Focused.MultiSelectSelector = t.Focused.MultiSelectSelector.Foreground(orange)
	t.Group.Title = t.Group.Title.Foreground(orange)

	softOrange := lipgloss.Color("#FFB347")

	t.Blurred.Title = t.Blurred.Title.Foreground(softOrange)
	t.Blurred.TextInput.Placeholder = t.Blurred.TextInput.Placeholder.Foreground(lipgloss.Color("#997040"))
	t.Blurred.SelectedOption = t.Blurred.SelectedOption.Foreground(softOrange)
	t.Blurred.FocusedButton = t.Blurred.FocusedButton.Background(softOrange)
	t.Blurred.NextIndicator = t.Blurred.NextIndicator.Foreground(softOrange)

	return t
}

type guestForm struct {
	firstName        string
	lastName         string
	partnerFirstName string
	partnerLastName  string
	isFamily         bool
	children         string
	events           []string
}

func (gf *guestForm) build() *huh.Form { //nolint: funlen
	return huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("First Name").
				Placeholder("Ali").
				Value(&gf.firstName).
				Validate(huh.ValidateNotEmpty()),
			huh.NewInput().
				Title("Last Name").
				Placeholder("Irani").
				Value(&gf.lastName).
				Validate(huh.ValidateNotEmpty()),
		).Title("Guest Information"),

		huh.NewGroup(
			huh.NewInput().
				Title("Partner's First Name").
				Description("Leave empty if no partner").
				Placeholder("Maryam").
				Value(&gf.partnerFirstName),
			huh.NewInput().
				Title("Partner's Last Name").
				Placeholder("Akhyani").
				Value(&gf.partnerLastName).
				Validate(func(s string) error {
					if gf.partnerFirstName != "" && s == "" {
						return errPartnerLastNameRequired
					}

					return nil
				}),
		).Title("Partner Information"),

		huh.NewGroup(
			huh.NewMultiSelect[string]().
				Title("Invited to").
				Description("Which ceremonies is this guest invited to?").
				Options(eventOptions()...).
				Value(&gf.events).
				Validate(func(selected []string) error {
					if len(selected) == 0 {
						return errAtLeastOneEvent
					}

					return nil
				}),
		).Title("Invitation"),

		huh.NewGroup(
			huh.NewConfirm().
				Title("Is this a family invitation?").
				Affirmative("Yes").
				Negative("No").
				Value(&gf.isFamily),
			huh.NewInput().
				Title("Number of Children").
				Placeholder("0").
				Value(&gf.children).
				Validate(func(s string) error {
					if s == "" {
						return nil
					}

					n, err := strconv.Atoi(s)
					if err != nil {
						return errMustBeNumber
					}

					if n < 0 {
						return errCannotBeNegative
					}

					return nil
				}),
		).Title("Family Details"),
	).WithTheme(huh.ThemeFunc(weddingTheme)).
		WithViewHook(func(v tea.View) tea.View {
			v.AltScreen = true

			return v
		})
}

func (gf *guestForm) numChildren() int {
	if gf.children == "" {
		return 0
	}

	n, _ := strconv.Atoi(gf.children)

	return n
}

func main(lc fx.Lifecycle, shutdowner fx.Shutdowner, svc service.GuestSvc) {
	gf := &guestForm{
		firstName:        "",
		lastName:         "",
		partnerFirstName: "",
		partnerLastName:  "",
		isFamily:         false,
		children:         "",
		events:           model.EventNames(model.AllEvents()),
	}
	form := gf.build()

	lc.Append(
		fx.StartHook(func(ctx context.Context) error {
			go func() {
				defer func() { _ = shutdowner.Shutdown() }()

				if err := form.Run(); err != nil {
					if errors.Is(err, huh.ErrUserAborted) {
						return
					}

					pterm.Fatal.Printfln("form failed: %s", err)

					return
				}

				guest, err := svc.New(ctx, service.NewGuest{
					FirstName:        gf.firstName,
					LastName:         gf.lastName,
					PartnerFirstName: gf.partnerFirstName,
					PartnerLastName:  gf.partnerLastName,
					IsFamily:         gf.isFamily,
					Children:         gf.numChildren(),
					Events:           strings.Join(gf.events, ","),
				})
				if err != nil {
					pterm.Error.Printfln("failed to create guest: %s", err)

					return
				}

				pterm.Success.Printfln("Guest created: %s %s (ID: %s)", guest.FirstName, guest.LastName, guest.ID)

				if guest.SpouseFirstName != nil {
					pterm.Info.Printfln("Partner: %s %s", *guest.SpouseFirstName, *guest.SpouseLastName)
				}

				pterm.Info.Printfln("Invited to: %s", guest.Events)

				if gf.isFamily {
					pterm.Info.Printfln("Family invitation with %d children", gf.numChildren())
				}
			}()

			return nil
		}),
	)
}

// Register insert command.
func Register() *cli.Command {
	//nolint: exhaustruct_v5
	return &cli.Command{
		Name:        "insert",
		Aliases:     []string{"new"},
		Description: "Insert a new guest",
		Action: func(_ context.Context, _ *cli.Command) error {
			return app.Run(
				app.Providers(),
				fx.Invoke(main),
			)
		},
	}
}

// Command spice-grading-and-blending-app grades spice lots by their test
// results and plans, weighs and releases blends made of them.
package main

import (
	"log"

	"zenvosoft.com/spice-grading-and-blending-app/internal/domain"
	"zenvosoft.com/spice-grading-and-blending-app/internal/handlers"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/auth"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/web"
	"zenvosoft.com/spice-grading-and-blending-app/ui"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	app, err := web.New(web.Config{
		Name:      "Spice Grading and Blending",
		Tagline:   "Grades from test results, and blends that meet their limits before the first bag is opened.",
		Accent:    "#a3480a",
		Port:      8084,
		RoleNames: map[string]string{auth.Operator: "Blender or lab", auth.Supervisor: "Quality manager"},
		Nav: []web.NavItem{
			{Label: "Dashboard", Path: "/dashboard", Role: auth.Viewer},
			{Label: "Lots", Path: "/lots", Role: auth.Viewer},
			{Label: "Lab results", Path: "/results", Role: auth.Viewer},
			{Label: "Cleaning and grinding", Path: "/jobs", Role: auth.Viewer},
			{Label: "Blend batches", Path: "/batches", Role: auth.Viewer},
			{Label: "Recipes", Path: "/recipes", Role: auth.Viewer},
			{Label: "Trace", Path: "/trace", Role: auth.Viewer},
			{Label: "Reports", Path: "/reports", Role: auth.Viewer},
			{Label: "Spices and grades", Path: "/spices", Role: auth.Viewer},
			{Label: "Test properties", Path: "/properties", Role: auth.Viewer},
			{Label: "Suppliers", Path: "/suppliers", Role: auth.Viewer},
			{Label: "Settings", Path: "/settings", Role: auth.Supervisor},
		},
		Templates: ui.Templates,
		Static:    ui.Static,
	})
	if err != nil {
		return err
	}
	handlers.Register(app, domain.New(app.DB, app.Audit))
	return app.Run()
}

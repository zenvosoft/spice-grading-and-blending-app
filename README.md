# Spice Grading and Blending App

Grades lots of spices by their laboratory results, works out blends from the lots in stock, and follows each batch
from the scale to the released lot. Made for spice houses, blenders and seasoning makers.

**Status:** compiled with Go 1.27.5 and checked on Windows on 22 December 2026 by an automated run through its
pages, forms and API with test data. It has not been used in production: work out some past batches first and compare
the forecast with your test reports.

## Features

- **Grades with your own limits** for any property the laboratory measures: moisture, volatile oil, ash, piperine,
  curcumin, colour value and others. The page of a lot shows which grade it reaches and which limit it misses.
- **Laboratory results** by hand, from a CSV list or over the API, with several samples for each property.
- **Bought and given grade** compared for each supplier.
- **Cleaning, sieving and grinding** with new lots, waste, yield and cost.
- **Recipes** with versions, approval, a range for each share and quality limits for the blend.
- **Cheapest mix** of the lots in stock that keeps every share and every limit, or the target shares from the oldest
  lots first. You can also choose the lots by hand and see the forecast.
- **Weighing** with a tolerance for each lot. A lot that is not on the plan is refused. Scales can send weights.
- **Allergens**: a batch in a mixer that held an allergen before needs a confirmed cleaning.
- **Mixing test** with samples from several places of a batch, and a release only when all limits are met.
- **Quality sheet and weighing sheet** for printing.
- **Trace** from a supplier lot to the customers and back, with a hold for everything that is still here.
- **Reports** on stock, suppliers, batches, forecast against test, and yield.

<!-- included -->
## Included in the application

- Setup page that creates the first administrator with a one-time code from the console
- Users with four roles, password change and an administrator page to manage them
- API tokens with their own role, which can be revoked at any time
- Audit trail of changes, with who, when and what
- Download of a backup of all records from the browser
- Pages that adapt to phones, tablets and wide screens, and a print layout
- One program file with all pages inside: no database server, no Node.js, no Docker, no third-party packages
<!-- /included -->

## Run

Needs Go 1.24 or later. There are no other dependencies.

    go run .

Open http://127.0.0.1:8084. On the first start, the console prints a setup code for creating the
administrator.

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADDR` | `127.0.0.1:8084` | Address to listen on. Use `0.0.0.0:8084` to reach it from other computers |
| `DATA_DIR` | `data` | Folder for the database |
| `TLS_CERT`, `TLS_KEY` | empty | Certificate files for HTTPS |
| `COOKIE_SECURE` | empty | Set to `true` behind an HTTPS proxy |

## Set up

1. Settings: company, mixers, kinds of jobs, allowed loss, samples of the mixing test and the margin of the plan.
2. Test properties. Mark the one that is the moisture, and those whose results are given on dry basis.
3. Spices, one for each form such as whole and ground. Salt and carriers are used without a grade.
4. Grades of each spice, the best with rank 1, and their limits.
5. Suppliers, then the recipes with components and limits. A quality manager approves them.

## Rules and formulas

- The mean of the samples counts, from the latest report that has the property. A grade is reached when all its
  properties have a result within the limits. The limits belong to the allowed range.
- A lot never gets a better grade than its results allow. A lower one needs a remark.
- A new result that no longer fits takes the grade or the release away and puts the lot on hold.
- Forecast of a blend = Σ(kg × value) ÷ Σ kg. For a property on dry basis, the dry matter counts instead of the
  weight: dry matter = kg × (1 − moisture ÷ 100).
- Cheapest mix: the lowest Σ(kg × cost per kg) that keeps the range of each share, the free stock and all limits. It
  is solved as a linear program with the simplex method. The limits are narrowed by the margin of the settings. Lots
  without a needed result are left out.
- Weighing: the difference from the plan may be at most the tolerance of the recipe. A quality manager can accept
  more with a remark. Before mixing, shares and limits are checked again with the weighed amounts. The range of each
  share is then widened by the tolerance.
- Variation of the mixing test: CV % = standard deviation of the samples ÷ mean × 100.
- Cost per kg after a job = (kg taken × cost per kg + cost of the job) ÷ kg of the products. After mixing = material
  cost ÷ kg out.
- A blend ends with its shelf life or with its shortest spice, whichever is first.

No limits are included. Take them from your contracts and from the standards you work with, for example the ISO
specifications for single spices, the quality minima of the European Spice Association or the cleanliness
specifications of the American Spice Trade Association. Limits for contaminants and the rules for allergen labels come
from the food law of the country of sale.

<!-- pages -->
## Pages

| Page | Address | Lowest role |
|---|---|---|
| Dashboard | `/dashboard` | Viewer |
| Lots | `/lots` | Viewer |
| Lab results | `/results` | Viewer |
| Cleaning and grinding | `/jobs` | Viewer |
| Blend batches | `/batches` | Viewer |
| Recipes | `/recipes` | Viewer |
| Trace | `/trace` | Viewer |
| Reports | `/reports` | Viewer |
| Spices and grades | `/spices` | Viewer |
| Test properties | `/properties` | Viewer |
| Suppliers | `/suppliers` | Viewer |
| Settings | `/settings` | Quality manager |
| Users | `/admin/users` | Administrator |
| API tokens | `/admin/tokens` | Administrator |
| Audit trail | `/admin/audit` | Administrator |
| Download backup | `/admin/backup` | Administrator |
| Public start page | `/` | none |
| Health check | `/healthz` | none |
<!-- /pages -->

## Roles

| Role | Can do |
| --- | --- |
| Viewer | Read everything and trace |
| Blender or lab | Also receive lots, enter results, give grades, record jobs, plan, weigh and mix batches, record dispatches, and put lots on hold |
| Quality manager | Also release blends, lift holds, accept weights outside the tolerance, withdraw reports, change stock, cancel jobs, lots and dispatches, hold a whole trace, manage recipes, spices, grades, properties, suppliers and settings |
| Administrator | Also manage users, API tokens, the audit trail and backups |

## API

An administrator creates tokens under "API tokens". The first call is for a scale, the second for a laboratory
system.

    curl -X POST http://127.0.0.1:8084/api/v1/weighings -H "Authorization: Bearer TOKEN" \
      -d '{"id":"scale1-000123","batch":"M-00001","lot":"S-00002","kg":98.4}'

    curl -X POST http://127.0.0.1:8084/api/v1/results -H "Authorization: Bearer TOKEN" \
      -d '{"lot":"S-00002","tested":"2026-12-22","lab":"House lab","report":"R-17","results":{"MOI":[9.8,10.1]}}'

    curl -H "Authorization: Bearer TOKEN" http://127.0.0.1:8084/api/v1/batches/M-00001

A new weighing answers 201. The same `id` with the same data answers 200 and books nothing, so a scale may send it
twice. A refused request answers 422 with an `error` text.

<!-- endpoints -->
### All API endpoints

| Method | Address | Lowest role |
|---|---|---|
| GET | `/api/v1/lots/{number}` | Viewer |
| GET | `/api/v1/batches/{number}` | Viewer |
| POST | `/api/v1/weighings` | Blender or lab |
| POST | `/api/v1/results` | Blender or lab |
<!-- /endpoints -->

## Limits

- The forecast holds for properties that average by weight. It does not fit bulk density, particle size, or colour
  seen by eye.
- No scale and no laboratory instrument was tested. A small program next to the device must send its values to the
  API.
- The mixing test is only as good as the samples. The application does not check where they were taken.
- A finished blend cannot be used as a component of another recipe.
- The cheapest mix may choose very small amounts of a lot. Check the plan before you open it for weighing.
- The confirmed cleaning is a statement of the operator. It does not prove that no allergen is left.
- No label design, purchase orders, invoices or accounting. Costs have no currency; use one for all entries.
- All times are those of the computer that runs the application.

<!-- zenvosoft -->
## Data and security

- Data is stored in the data folder. Every change is written to disk before it is confirmed, and replayed after a crash.
- Passwords are stored as salted PBKDF2-SHA256 hashes with 600,000 rounds. API tokens are stored as hashes only.
- Sign-in is blocked for a few minutes after repeated wrong passwords, and sessions end after 12 hours.
- Forms are protected against cross-site requests, and pages are sent with a content security policy.
- The server listens on this computer only until you change `ADDR`. Turn on HTTPS before you use it over a network.
- To restore the records, save the backup as `snapshot.json` in an empty data folder and start the application. Files that the application keeps outside its records, where it has any, must be copied separately.

## Project layout

    main.go                 settings and start
    internal/domain/        records, business rules and calculations
    internal/handlers/      pages, forms, CSV exports and JSON API
    internal/platform/      storage, sign-in, audit trail and web server
    ui/templates/           HTML pages
    ui/static/              styles

Build one program file with `go build -trimpath -o bin/ .`

## About Zenvosoft

[Zenvosoft](https://www.zenvosoft.com) provides engineering and technology services for small and medium
businesses, with 20+ years of experience in software, automation and IT projects. We start with the work
your team does today, agree on a measurable result, and hand over code and documentation your team can maintain.

**What we do**

- [AI engineering](https://www.zenvosoft.com/services/ai-solutions)
- [Factory automation](https://www.zenvosoft.com/services/factory-automation)
- [Custom software](https://www.zenvosoft.com/services/custom-software-development)
- [Business automation](https://www.zenvosoft.com/services/business-process-automation)
- [Cloud and DevOps](https://www.zenvosoft.com/services/cloud-devops)
- [Data and analytics](https://www.zenvosoft.com/services/data-engineering-analytics)
- [Managed IT and security](https://www.zenvosoft.com/services/managed-it-cybersecurity)
- [Digital platforms](https://www.zenvosoft.com/services/commerce-digital-platforms)
- [SEO, technical SEO and AEO](https://www.zenvosoft.com/services/seo-technical-seo-aeo)

## Contact

Do you want this application adapted to your site, connected to your machines or ERP, or installed for you?

- Contact page: https://www.zenvosoft.com/contact
- Email: [hello@zenvosoft.com](mailto:hello@zenvosoft.com)
- Website: https://www.zenvosoft.com

## Contributors

Designed, written and maintained by **Zenvosoft**.

Copyright 2026 Zenvosoft.
<!-- /zenvosoft -->

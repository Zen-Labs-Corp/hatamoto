# deploy/demo/charity/seed.sh - sample content for the charity demo. Sourced by scripts/demo-seed-kit.sh charity
# (contract in that script's header); it is not run on its own.
#
# The kit brings its own pages, menus, forms and content types (causes, campaigns, impact reports, volunteer
# roles), so the template is the kit as applied. The kit grants every permission of its own plugins itself.
#
# Not seeded, and why:
#  - Gifts and refunds: they need Stripe, and the demo allows no outbound request.
#  - Receipts and form alerts: no email leaves the demo.
#  - Sample campaigns, causes and reports: a follow-up; the pages show their empty states until then.
KIT_GRANTS=""
VERIFY_PATHS=(/ /donate /about /get-involved /faq /contact)
SITE="Small charity demo"

seed_content() {
  echo "note: charity: no sample campaigns, causes or reports are seeded; gifts need Stripe (blocked) and mail is off"
}

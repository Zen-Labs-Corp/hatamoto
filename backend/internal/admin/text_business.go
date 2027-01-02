package admin

import (
	"hatamoto.dev/core/internal/bizprofile"
	"hatamoto.dev/core/internal/i18n"
)

// Field labels of the business form used on more than one path.
var (
	msgBizWebAddress = i18n.AM("admin.business.web_address", "Web address")
	msgBizPhone      = i18n.AM("admin.business.phone", "Phone")
	msgBizAreaServed = i18n.AM("admin.business.area_served", "Area served")
	msgBizOpens      = i18n.AM("admin.business.opens", "Opens")
	msgBizCloses     = i18n.AM("admin.business.closes", "Closes")
	msgBizUnit       = i18n.AM("admin.business.unit", "Unit")
	msgBizValue      = i18n.AM("admin.business.value", "Value")
	msgBizAmenities  = i18n.AM("admin.business.amenities", "Amenities")
)

// businessTitles names the label id of every titled field of the business form
// (businessSchemaTpl + localeAddressProps), by dotted path without indices. The
// English of each id is the schema title (TestBusinessTitlesCoverSchema).
var businessTitles = map[string]string{
	"name":                              i18n.AM("admin.business.legal_name", "Legal name"),
	"alternate_name":                    i18n.AM("admin.business.alternate_name", "Alternate name"),
	"business_type":                     i18n.AM("admin.business.business_type", "Business type"),
	"slogan":                            i18n.AM("admin.business.slogan", "Slogan"),
	"founding_date":                     i18n.AM("admin.business.founding_date", "Founding date"),
	"employees_min":                     i18n.AM("admin.business.employees_from", "Employees from"),
	"employees_max":                     i18n.AM("admin.business.employees_to", "Employees to"),
	"tax_id":                            i18n.AM("admin.business.tax_id", "Tax ID"),
	"vat_id":                            i18n.AM("admin.business.vat_id", "VAT ID"),
	"country_name":                      i18n.AM("admin.business.country_name", "Country name"),
	"image":                             i18n.AM("admin.business.image", "Image"),
	"logo_object":                       i18n.AM("admin.business.logo_object", "Print the logo with its width and height"),
	"no_office":                         i18n.AM("admin.business.no_office", "No office in this locale"),
	"office":                            i18n.AM("admin.business.office", "This locale has an office"),
	"naics":                             i18n.AM("admin.business.naics_code", "NAICS code"),
	"isic":                              i18n.AM("admin.business.isic_code", "ISIC code"),
	"duns":                              i18n.AM("admin.business.duns_number", "D-U-N-S number"),
	"lei":                               i18n.AM("admin.business.lei", "LEI"),
	"gln":                               i18n.AM("admin.business.gln", "GLN"),
	"founders":                          i18n.AM("admin.business.founders", "Founders"),
	"founders.url":                      msgBizWebAddress,
	"parent_organisation.url":           msgBizWebAddress,
	"services.url":                      msgBizWebAddress,
	"memberships.url":                   msgBizWebAddress,
	"parent_organisation":               i18n.AM("admin.business.parent_organisation", "Parent organisation"),
	"brands":                            i18n.AM("admin.business.brands", "Brands"),
	"address":                           i18n.AM("admin.business.postal_address", "Postal address"),
	"address.street":                    i18n.AM("admin.business.street", "Street"),
	"address.city":                      i18n.AM("admin.business.city", "City"),
	"address.state":                     i18n.AM("admin.business.state_or_region", "State or region"),
	"address.postal_code":               i18n.AM("admin.business.postal_code", "Postal code"),
	"address.country":                   i18n.AM("admin.business.country", "Country"),
	"address.po_box":                    i18n.AM("admin.business.po_box", "PO box"),
	"address.lat":                       i18n.AM("admin.business.latitude", "Latitude"),
	"address.lng":                       i18n.AM("admin.business.longitude", "Longitude"),
	"address.map_url":                   i18n.AM("admin.business.map_address", "Map address"),
	"address.gbp_url":                   i18n.AM("admin.business.business_profile_address", "Business profile address"),
	"phone":                             msgBizPhone,
	"contact_points.phone":              msgBizPhone,
	"fax":                               i18n.AM("admin.business.fax", "Fax"),
	"contact_points":                    i18n.AM("admin.business.contact_points", "Contact points"),
	"contact_points.type":               i18n.AM("admin.business.type", "Type"),
	"contact_points.area_served":        msgBizAreaServed,
	"area_served":                       msgBizAreaServed,
	"contact_points.available_language": i18n.AM("admin.business.languages", "Languages"),
	"hours_note":                        i18n.AM("admin.business.hours_note", "Hours note"),
	"opening_hours":                     i18n.AM("admin.business.opening_hours", "Opening hours"),
	"opening_hours.days":                i18n.AM("admin.business.days", "Days"),
	"opening_hours.opens":               msgBizOpens,
	"special_hours.opens":               msgBizOpens,
	"opening_hours.closes":              msgBizCloses,
	"special_hours.closes":              msgBizCloses,
	"special_hours":                     i18n.AM("admin.business.special_opening_hours", "Special opening hours"),
	"special_hours.from":                i18n.AM("admin.business.from", "From"),
	"special_hours.to":                  i18n.AM("admin.business.to", "To"),
	"special_hours.closed":              i18n.AM("admin.business.closed", "Closed"),
	"currency":                          i18n.AM("admin.business.currency", "Currency"),
	"price_range":                       i18n.AM("admin.business.price_range", "Price range"),
	"geo_region":                        i18n.AM("admin.business.geo_region", "Geo region"),
	"service_radius_km":                 i18n.AM("admin.business.service_radius_km", "Service radius (km)"),
	"payment_methods":                   i18n.AM("admin.business.payment_methods", "Payment methods"),
	"accepts_reservations":              i18n.AM("admin.business.accepts_reservations", "Accepts reservations"),
	"booking_url":                       i18n.AM("admin.business.booking_address", "Booking address"),
	"order_url":                         i18n.AM("admin.business.online_ordering_address", "Online ordering address"),
	"menu_url":                          i18n.AM("admin.business.menu_address", "Menu address"),
	"catalog_name":                      i18n.AM("admin.business.catalogue_name", "Catalogue name"),
	"service_provider":                  i18n.AM("admin.business.service_provider", "Show the organisation as each service's provider"),
	"services":                          i18n.AM("admin.business.services", "Services"),
	"services.price":                    i18n.AM("admin.business.price", "Price"),
	"services.price_min":                i18n.AM("admin.business.price_from", "Price from"),
	"services.price_max":                i18n.AM("admin.business.price_to", "Price to"),
	"services.unit_text":                msgBizUnit,
	"additional_properties.unit_text":   msgBizUnit,
	"additional_properties":             i18n.AM("admin.business.additional_properties", "Additional properties"),
	"additional_properties.value":       msgBizValue,
	"additional_properties.min_value":   i18n.AM("admin.business.lowest", "Lowest"),
	"additional_properties.max_value":   i18n.AM("admin.business.highest", "Highest"),
	"knows_about":                       i18n.AM("admin.business.knows_about", "Knows about"),
	"awards":                            i18n.AM("admin.business.awards", "Awards"),
	"memberships":                       i18n.AM("admin.business.memberships", "Memberships"),
	"amenity_presets":                   msgBizAmenities,
	"amenity_presets.parking":           i18n.AM("admin.business.parking", "Parking"),
	"amenity_presets.wheelchair_access": i18n.AM("admin.business.wheelchair_access", "Wheelchair access"),
	"amenity_presets.wifi":              i18n.AM("admin.business.wifi", "Wifi"),
	"amenity_presets.toilets":           i18n.AM("admin.business.toilets", "Toilets"),
	"amenity_presets.air_conditioning":  i18n.AM("admin.business.air_conditioning", "Air conditioning"),
	"amenities":                         i18n.AM("admin.business.other_amenities", "Other amenities"),
	"amenities.value":                   i18n.AM("admin.business.available", "Available"),
	"public_access":                     i18n.AM("admin.business.open_to_the_public", "Open to the public"),
	"free_entry":                        i18n.AM("admin.business.free_entry", "Free entry"),
	"sameas":                            i18n.AM("admin.business.profile_addresses", "Profile addresses"),
	"rating":                            i18n.AM("admin.business.aggregate_rating", "Aggregate rating"),
	"rating.value":                      i18n.AM("admin.business.rating_value", "Rating value"),
	"rating.best":                       i18n.AM("admin.business.best_rating", "Best rating"),
	"rating.worst":                      i18n.AM("admin.business.worst_rating", "Worst rating"),
	"rating.count":                      i18n.AM("admin.business.number_of_ratings", "Number of ratings"),
	"rating.count_type":                 i18n.AM("admin.business.count_is", "Count is"),
	"description":                       msgCommonDescription,
	"services.description":              msgCommonDescription,
	"founders.name":                     msgCommonName,
	"parent_organisation.name":          msgCommonName,
	"contact_points.name":               msgCommonName,
	"services.name":                     msgCommonName,
	"additional_properties.name":        msgCommonName,
	"memberships.name":                  msgCommonName,
	"amenities.name":                    msgCommonName,
	"email":                             msgCommonEmail,
	"contact_points.email":              msgCommonEmail,
}

// Section headings of the business form (x-hm-group), by their schema text.
var businessGroupIDs = map[string]string{
	"Organisation":          i18n.AM("admin.business.group_organisation", "Organisation"),
	"Address":               i18n.AM("admin.business.group_address", "Address"),
	"Reach":                 i18n.AM("admin.business.group_reach", "Reach"),
	"Opening hours":         i18n.AM("admin.business.group_opening_hours", "Opening hours"),
	"Commerce":              i18n.AM("admin.business.group_commerce", "Commerce"),
	"Services":              i18n.AM("admin.business.group_services", "Services"),
	"Additional properties": i18n.AM("admin.business.group_additional_properties", "Additional properties"),
	"Expertise & amenities": i18n.AM("admin.business.group_expertise_amenities", "Expertise & amenities"),
	"Profiles & rating":     i18n.AM("admin.business.group_profiles_rating", "Profiles & rating"),
}

// What the Add button of each business list adds (x-hm-item-label, inside "Add {name}"), by path.
var businessItemIDs = map[string]string{
	"founders":              i18n.AM("admin.business.item_founder", "founder"),
	"brands":                i18n.AM("admin.business.item_brand", "brand"),
	"contact_points":        i18n.AM("admin.business.item_contact_point", "contact point"),
	"opening_hours":         i18n.AM("admin.business.item_opening_hours", "opening hours"),
	"special_hours":         i18n.AM("admin.business.item_special_hours", "special opening hours"),
	"area_served":           i18n.AM("admin.business.item_area", "area"),
	"payment_methods":       i18n.AM("admin.business.item_payment_method", "payment method"),
	"services":              i18n.AM("admin.business.item_service", "service"),
	"additional_properties": i18n.AM("admin.business.item_property", "property"),
	"memberships":           i18n.AM("admin.business.item_membership", "membership"),
	"amenities":             i18n.AM("admin.business.item_amenity", "amenity"),
	"sameas":                i18n.AM("admin.business.item_profile_address", "profile address"),
}

// The choices of the business form's selects. The not stated choice is the empty
// option of a tri-state field: unset, so nothing is printed (and a locale card
// inherits the site-wide answer).
var (
	msgBizNotStated           = i18n.AM("admin.business.not_stated", "Not stated")
	msgBizOptionYes           = i18n.AM("admin.business.option_yes", "Yes")
	msgBizOptionNo            = i18n.AM("admin.business.option_no", "No")
	msgBizOptionRatings       = i18n.AM("admin.business.option_ratings", "Ratings")
	msgBizOptionReviews       = i18n.AM("admin.business.option_reviews", "Reviews")
	msgBizHelpChooseNotStated = i18n.AM("admin.business.help_choose_not_stated", "Choose {choice} to say nothing.")
)

// businessHelps names the help id of each business field that has one, by dotted
// path without indices. {choice} is the "Not stated" option.
var businessHelps = map[string]string{
	"tax_id":                            i18n.AM("admin.business.help_tax_id", "The tax or company number printed on invoices."),
	"description":                       i18n.AM("admin.business.help_description", "Empty uses the tagline."),
	"founding_date":                     i18n.AM("admin.business.help_founding_date", "A year, like 2009, or a full date, like 2009-04-30"),
	"logo_object":                       i18n.AM("admin.business.help_logo_object", "Only when the logo size is known. Otherwise the logo prints as an address."),
	"contact_points.available_language": i18n.AM("admin.business.help_available_language", "A language name, like English. Empty uses the locale's language."),
	"rating.best":                       i18n.AM("admin.business.help_rating_best", "The top of your scale. Empty means 5."),
	"rating.worst":                      i18n.AM("admin.business.help_rating_worst", "The bottom of your scale. Empty means 0."),
	"hours_note":                        i18n.AM("admin.business.help_hours_note", "Free text, like Mon to Fri 9 to 5. Themes and the contact point show it as written."),
	"opening_hours.days":                i18n.AM("admin.business.help_days", "Day names separated by commas, like Monday, Tuesday."),
	"special_hours.to":                  i18n.AM("admin.business.help_special_to", "Leave empty for a single day"),
	"special_hours.closed":              i18n.AM("admin.business.help_special_closed", "Closed all day; the times are ignored."),
	"rating.value":                      i18n.AM("admin.business.help_rating_value", "Within your best and worst rating, 0 to 5 when those are empty. Search engines may ignore a rating you state yourself."),
	"currency":                          i18n.AM("admin.business.help_currency", "A three letter code, like USD"),
	"geo_region":                        i18n.AM("admin.business.help_geo_region", "Printed as a geo.region tag on this locale's pages."),
	"area_served":                       i18n.AM("admin.business.help_area_served", "Places this business serves, separated by commas."),
	"sameas":                            i18n.AM("admin.business.help_sameas", "Social and directory profile addresses."),
	"naics":                             i18n.AM("admin.business.help_naics", "Two to six digits."),
	"isic":                              i18n.AM("admin.business.help_isic", "Four digits, ISIC revision 4."),
	"duns":                              i18n.AM("admin.business.help_duns", "Nine digits."),
	"lei":                               i18n.AM("admin.business.help_lei", "Twenty letters and digits."),
	"gln":                               i18n.AM("admin.business.help_gln", "Thirteen digits."),
	"service_radius_km":                 i18n.AM("admin.business.help_service_radius", "Kilometres around the coordinates of each locale card. Applies to locale cards that have both coordinates."),
	"brands":                            i18n.AM("admin.business.help_brands", "Brand names, separated by commas."),
	"payment_methods":                   i18n.AM("admin.business.help_payment_methods", "Like Cash or Visa, separated by commas."),
	"accepts_reservations":              msgBizHelpChooseNotStated,
	"service_provider":                  msgBizHelpChooseNotStated,
	"catalog_name":                      i18n.AM("admin.business.help_catalog_name", "Empty prints \"Services\"."),
	"services.url":                      i18n.AM("admin.business.help_service_url", "Full address, or a path such as /services/seo: on a locale page it opens under that locale."),
	"services.unit_text":                i18n.AM("admin.business.help_service_unit", "For example MONTH or HOUR."),
	"additional_properties":             i18n.AM("admin.business.help_additional_properties", "Extra facts printed on the organisation, like a score. Lowest and Highest are optional numbers."),
	"additional_properties.value":       i18n.AM("admin.business.help_property_value", "A number, like 9.6, or text."),
	"additional_properties.unit_text":   i18n.AM("admin.business.help_property_unit", "For example POINTS or PERCENT."),
	"amenity_presets":                   i18n.AM("admin.business.help_amenity_presets", "Choose {choice} on a line to say nothing about it."),
	"awards":                            i18n.AM("admin.business.help_awards", "One award per line. Commas stay part of the title."),
	"amenities":                         i18n.AM("admin.business.help_amenities", "Features beyond the list above."),
	"knows_about":                       i18n.AM("admin.business.help_knows_about", "Topics this business is expert in, one per line."),
	"address.lat":                       i18n.AM("admin.business.help_lat", "Between -90 and 90"),
	"address.lng":                       i18n.AM("admin.business.help_lng", "Between -180 and 180"),
}

// Helps only the default card has.
var (
	msgBizHelpOffice        = i18n.AM("admin.business.help_office", "Prints a LocalBusiness of the business type on this locale's pages when it has a street or city, on a one-language site too.")
	msgBizHelpDefaultName   = i18n.AM("admin.business.help_default_name", "Names your organisation and is printed as its legal name. Empty uses the site name.")
	msgBizHelpDefaultRadius = i18n.AM("admin.business.help_default_service_radius", "Kilometres around the coordinates. Needs both coordinates.")
	msgBizHelpDefaultImage  = i18n.AM("admin.business.help_default_image", "A photo of this business.")
)

// summaryLabels name the fields whose word in an error summary or an inherit
// switch differs from the field label, by dotted path without indices.
var summaryLabels = map[string]string{
	"name":             msgCommonName,
	"logo_object":      i18n.AM("admin.business.seg_logo_object", "Logo object"),
	"no_office":        i18n.AM("admin.business.seg_no_office", "No office"),
	"office":           i18n.AM("admin.business.seg_office", "Office"),
	"address":          i18n.AM("admin.business.seg_address", "Address"),
	"special_hours":    i18n.AM("admin.business.seg_special_hours", "Special hours"),
	"service_provider": i18n.AM("admin.business.seg_service_provider", "Service provider"),
	"amenity_presets":  i18n.AM("admin.business.seg_amenity_presets", "Amenity presets"),
	"amenities":        msgBizAmenities,
	"amenities.value":  msgBizValue,
	"public_access":    i18n.AM("admin.business.seg_public_access", "Public access"),
	"sameas":           i18n.AM("admin.business.seg_sameas", "Profile address"),
	"rating":           i18n.AM("admin.business.seg_rating", "Rating"),
	"rating.value":     msgBizValue,
	"rating.best":      i18n.AM("admin.business.seg_best", "Best"),
	"rating.worst":     i18n.AM("admin.business.seg_worst", "Worst"),
	"rating.count":     i18n.AM("admin.business.seg_count", "Count"),
}

// businessTypeIDs names the label id of every business type (bizprofile.Types),
// by its schema.org code. The English of each id is bizprofile.TypeLabel of the
// code (TestBusinessTypesCoverTypes); the code itself is stored data.
var businessTypeIDs = map[string]string{
	"LocalBusiness":               i18n.AM("admin.business.type_local_business", "Local business"),
	"AccountingService":           i18n.AM("admin.business.type_accounting_service", "Accounting service"),
	"Aquarium":                    i18n.AM("admin.business.type_aquarium", "Aquarium"),
	"AutoRepair":                  i18n.AM("admin.business.type_auto_repair", "Auto repair"),
	"BarOrPub":                    i18n.AM("admin.business.type_bar_or_pub", "Bar or pub"),
	"Bakery":                      i18n.AM("admin.business.type_bakery", "Bakery"),
	"BeautySalon":                 i18n.AM("admin.business.type_beauty_salon", "Beauty salon"),
	"BookStore":                   i18n.AM("admin.business.type_book_store", "Book store"),
	"Brewery":                     i18n.AM("admin.business.type_brewery", "Brewery"),
	"BuddhistTemple":              i18n.AM("admin.business.type_buddhist_temple", "Buddhist temple"),
	"CafeOrCoffeeShop":            i18n.AM("admin.business.type_cafe_or_coffee_shop", "Cafe or coffee shop"),
	"CatholicChurch":              i18n.AM("admin.business.type_catholic_church", "Catholic church"),
	"ChildCare":                   i18n.AM("admin.business.type_child_care", "Child care"),
	"Church":                      i18n.AM("admin.business.type_church", "Church"),
	"ClothingStore":               i18n.AM("admin.business.type_clothing_store", "Clothing store"),
	"DaySpa":                      i18n.AM("admin.business.type_day_spa", "Day spa"),
	"Dentist":                     i18n.AM("admin.business.type_dentist", "Dentist"),
	"Distillery":                  i18n.AM("admin.business.type_distillery", "Distillery"),
	"Electrician":                 i18n.AM("admin.business.type_electrician", "Electrician"),
	"EmploymentAgency":            i18n.AM("admin.business.type_employment_agency", "Employment agency"),
	"EventVenue":                  i18n.AM("admin.business.type_event_venue", "Event venue"),
	"FastFoodRestaurant":          i18n.AM("admin.business.type_fast_food_restaurant", "Fast food restaurant"),
	"FinancialService":            i18n.AM("admin.business.type_financial_service", "Financial service"),
	"FitnessCenter":               i18n.AM("admin.business.type_fitness_center", "Fitness center"),
	"Florist":                     i18n.AM("admin.business.type_florist", "Florist"),
	"GeneralContractor":           i18n.AM("admin.business.type_general_contractor", "General contractor"),
	"HairSalon":                   i18n.AM("admin.business.type_hair_salon", "Hair salon"),
	"HardwareStore":               i18n.AM("admin.business.type_hardware_store", "Hardware store"),
	"HealthClub":                  i18n.AM("admin.business.type_health_club", "Health club"),
	"HinduTemple":                 i18n.AM("admin.business.type_hindu_temple", "Hindu temple"),
	"HomeAndConstructionBusiness": i18n.AM("admin.business.type_home_and_construction_business", "Home and construction business"),
	"HVACBusiness":                i18n.AM("admin.business.type_hvac_business", "HVAC business"),
	"IceCreamShop":                i18n.AM("admin.business.type_ice_cream_shop", "Ice cream shop"),
	"InsuranceAgency":             i18n.AM("admin.business.type_insurance_agency", "Insurance agency"),
	"LegalService":                i18n.AM("admin.business.type_legal_service", "Legal service"),
	"Library":                     i18n.AM("admin.business.type_library", "Library"),
	"LodgingBusiness":             i18n.AM("admin.business.type_lodging_business", "Lodging business"),
	"MedicalBusiness":             i18n.AM("admin.business.type_medical_business", "Medical business"),
	"MedicalClinic":               i18n.AM("admin.business.type_medical_clinic", "Medical clinic"),
	"Mosque":                      i18n.AM("admin.business.type_mosque", "Mosque"),
	"MovingCompany":               i18n.AM("admin.business.type_moving_company", "Moving company"),
	"Museum":                      i18n.AM("admin.business.type_museum", "Museum"),
	"Notary":                      i18n.AM("admin.business.type_notary", "Notary"),
	"Optician":                    i18n.AM("admin.business.type_optician", "Optician"),
	"Park":                        i18n.AM("admin.business.type_park", "Park"),
	"PerformingArtsTheater":       i18n.AM("admin.business.type_performing_arts_theater", "Performing arts theater"),
	"Physician":                   i18n.AM("admin.business.type_physician", "Physician"),
	"Physiotherapy":               i18n.AM("admin.business.type_physiotherapy", "Physiotherapy"),
	"PlaceOfWorship":              i18n.AM("admin.business.type_place_of_worship", "Place of worship"),
	"Plumber":                     i18n.AM("admin.business.type_plumber", "Plumber"),
	"ProfessionalService":         i18n.AM("admin.business.type_professional_service", "Professional service"),
	"RealEstateAgent":             i18n.AM("admin.business.type_real_estate_agent", "Real estate agent"),
	"Restaurant":                  i18n.AM("admin.business.type_restaurant", "Restaurant"),
	"RoofingContractor":           i18n.AM("admin.business.type_roofing_contractor", "Roofing contractor"),
	"SelfStorage":                 i18n.AM("admin.business.type_self_storage", "Self storage"),
	"ShoppingCenter":              i18n.AM("admin.business.type_shopping_center", "Shopping center"),
	"SportsActivityLocation":      i18n.AM("admin.business.type_sports_activity_location", "Sports activity location"),
	"Store":                       i18n.AM("admin.business.type_store", "Store"),
	"Synagogue":                   i18n.AM("admin.business.type_synagogue", "Synagogue"),
	"TouristAttraction":           i18n.AM("admin.business.type_tourist_attraction", "Tourist attraction"),
	"TravelAgency":                i18n.AM("admin.business.type_travel_agency", "Travel agency"),
	"VeterinaryCare":              i18n.AM("admin.business.type_veterinary_care", "Veterinary care"),
	"Winery":                      i18n.AM("admin.business.type_winery", "Winery"),
	"Zoo":                         i18n.AM("admin.business.type_zoo", "Zoo"),
}

// profileMessageIDs names the message id of every bizprofile rule, by its Code.
// The English of each id is the rule's bizprofile message with its Args as
// placeholders (TestProfileMessagesEnglish).
var profileMessageIDs = map[bizprofile.Code]string{
	bizprofile.CodeInheritOnce:     i18n.AM("admin.business.err_inherit_once", "Use each inheritable field at most once."),
	bizprofile.CodeTooLong:         i18n.AP("admin.business.err_too_long", "Use at most {n} characters.", "one", "Use at most {n} character."),
	bizprofile.CodeEmail:           i18n.AM("admin.business.err_email", "Enter a valid email address."),
	bizprofile.CodeWebAddress:      i18n.AM("admin.business.err_web_address", "Enter a full web address starting with http:// or https://."),
	bizprofile.CodeTime:            i18n.AM("admin.business.err_time", "Use a 24 hour time such as 09:00."),
	bizprofile.CodeDate:            i18n.AM("admin.business.err_date", "Use a date such as 2030-01-31."),
	bizprofile.CodeRange:           i18n.AM("admin.business.err_range", "Enter a number between {min} and {max}."),
	bizprofile.CodeName:            i18n.AM("admin.business.err_name", "Enter a name."),
	bizprofile.CodePrice:           i18n.AM("admin.business.err_price", "Enter a price of 0 or more, such as 49.90."),
	bizprofile.CodeTooMany:         i18n.AP("admin.business.err_too_many", "Add at most {n} items.", "one", "Add at most {n} item."),
	bizprofile.CodeFoundingDate:    i18n.AM("admin.business.err_founding_date", "Use a year or a date such as 2009, 2009-05 or 2009-05-17."),
	bizprofile.CodeWholeFromZero:   i18n.AM("admin.business.err_whole_from_zero", "Enter a whole number of 0 or more."),
	bizprofile.CodeNotBelowMin:     i18n.AM("admin.business.err_not_below_min", "Enter a number that is not lower than the minimum."),
	bizprofile.CodeOrgAddress:      i18n.AM("admin.business.err_org_address", "Choose one of the listed address options."),
	bizprofile.CodeBusinessType:    i18n.AM("admin.business.err_business_type", "Choose a business type from the list."),
	bizprofile.CodeLatLng:          i18n.AM("admin.business.err_lat_lng", "Enter both latitude and longitude."),
	bizprofile.CodeDays:            i18n.AM("admin.business.err_days", "Choose days of the week."),
	bizprofile.CodeTimesOrClosed:   i18n.AM("admin.business.err_times_or_closed", "Enter the times, or tick Closed."),
	bizprofile.CodeCurrency:        i18n.AM("admin.business.err_currency", "Use a three letter currency code."),
	bizprofile.CodeNAICS:           i18n.AM("admin.business.err_naics", "Enter 2 to 6 digits."),
	bizprofile.CodeISIC:            i18n.AM("admin.business.err_isic", "Enter 4 digits."),
	bizprofile.CodeDUNS:            i18n.AM("admin.business.err_duns", "Enter 9 digits."),
	bizprofile.CodeLEI:             i18n.AM("admin.business.err_lei", "Enter 20 letters or digits."),
	bizprofile.CodeGLN:             i18n.AM("admin.business.err_gln", "Enter 13 digits."),
	bizprofile.CodeRadius:          i18n.AM("admin.business.err_radius", "Enter a distance in kilometres."),
	bizprofile.CodeServiceURL:      i18n.AM("admin.business.err_service_url", "Enter a full web address starting with http:// or https://, or a path starting with a single /, such as /services/seo."),
	bizprofile.CodePriceOrder:      i18n.AM("admin.business.err_price_order", "Price from must not be higher than Price to."),
	bizprofile.CodeValue:           i18n.AM("admin.business.err_value", "Enter a value."),
	bizprofile.CodeNumber:          i18n.AM("admin.business.err_number", "Enter a number, such as 9.6."),
	bizprofile.CodeWholeFromOne:    i18n.AM("admin.business.err_whole_from_one", "Enter a whole number of 1 or more."),
	bizprofile.CodeRatingValue:     i18n.AM("admin.business.err_rating_value", "Enter the rating value."),
	bizprofile.CodeDefaultInherits: i18n.AM("admin.business.err_default_inherits", "The default business inherits nothing."),
	bizprofile.CodeRatingNumber:    i18n.AM("admin.business.err_rating_number", "Enter a number such as 5."),
	bizprofile.CodeRatingBounds:    i18n.AM("admin.business.err_rating_bounds", "Enter a best rating higher than the worst."),
	bizprofile.CodeCountType:       i18n.AM("admin.business.err_count_type", "Choose ratings or reviews."),
}

package web

import "concerts/internal/store"

// noticeLabel is the tag of what a concert's venue says of it (Concert.VenueNotice), "" for nothing.
func noticeLabel(notice string) string {
	switch notice {
	case store.Cancelled:
		return "Annulé"
	case store.Postponed:
		return "Reporté"
	case store.Gone:
		return "Plus annoncé par la salle"
	}
	return ""
}

// noticeHint is what to do about an upcoming concert's notice, "" for nothing: cancelled says it all, and one
// postponed is dated anew once the venue gives the date.
func noticeHint(c store.Concert) string {
	switch {
	case c.VenueNotice == store.Postponed && !c.Rescheduled:
		return "Reporté\u202f: vérifie la date auprès de la salle."
	case c.VenueNotice == store.Gone:
		return "La salle ne l'annonce plus à cette date\u202f: vérifie auprès d'elle."
	}
	return ""
}

// noticedTitle is c's artist as it leaves the app (previews, shares, calendars), its notice first: « Annulé · Pomme ».
func noticedTitle(c store.Concert) string {
	if l := noticeLabel(c.VenueNotice); l != "" {
		return l + " · " + c.Artist
	}
	return c.Artist
}

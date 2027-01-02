# 0022: Members report bugs and ideas in the app

Status: accepted (2027-01-02, slice 60).

## Context

- « Une idée, un bug ? » was a footer link to `CONTACT_URL` (WhatsApp, mail): under the whole list, without context, and nothing told the author what became of the message.
- About 20 members in 3 groups, one operator; 5 members have notifications.

## Decision

- **A form in the app**, `/g/{secret}/feedback`: one sentence is enough. The message is stored, told to the operator by push apart from the source alerts ([ADR 0018](0018-source-alerts-by-push.md)), then read and answered on `/status`.
- **Who sees it**: its author, in the group it was sent from, and the operator. The form says so.
- **Attached**, listed on the form as stored: the page and outing one came from, the last server error this browser met within the hour, the `User-Agent`, the installed app or the browser with the window's size, the running version. Nothing else, and only names and patterns, never a raw path: it would hold the group secret.
- **Erased** once closed (« Fait », « Pas retenu »): the error, `User-Agent` and display, which only serve the diagnosis. A question (« Reçu » with a text) keeps them.
- **Deleted**: by its author while unanswered; with the member by `delete-member`, so an intruder's messages leave with them. `release` keeps them, as from « ancien membre ».
- **The answer**: a state and a short text, one per message, which another replaces, on a closed message too: a fix may turn out incomplete. The author gets a banner until they have seen it, and a notification ([ADR 0019](0019-notifications-act-or-inform.md)).
- **Limits**: 10 unanswered messages per account, 50 per group; an answer frees the place.
- `CONTACT_URL` stays as the other way, on the form and the 500 page: it needs no database.
- A wrong fact about an outing is not reported: the concert page says anyone can correct it, which takes as long.

## Rejected

- A prefilled WhatsApp message or mail: leaves the app, depends on `CONTACT_URL`'s kind, and nothing tells the author what became of it.
- A prefilled GitHub issue: members rarely have an account, and a public issue could show names or outings.
- Messages visible to the group, with « moi aussi »: intimidating, and much more to build for about 20 members.
- A conversation thread: the operator and the members already talk on WhatsApp.
- An image: the app accepts no file. To revisit if reports cannot be understood without one.

## Consequences

- The database and its copies now hold free text members wrote for one reader, and technical details of their browser while a message is open.
- Without an operator set (`set-operator`), messages wait unread.

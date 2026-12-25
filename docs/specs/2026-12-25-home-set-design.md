# Home set (جهیزیه)

Date: 2026-12-25. Builds on `2026-12-25-home-appliances-design.md`. Pages: `/appliances/set` and `/appliances/set/interview`.

## Who it is for

A couple, or their parents, who furnish a home from nothing. They buy 5 to 12 appliances over weeks, from one budget, and most do not know what size they need. Today they can only look at one appliance at a time.

| They need | Feature |
| --- | --- |
| To keep the model they decided on for each appliance | "Add to my set" on every model, in the lists and in the comparison. One model per appliance; another one replaces it |
| To see the whole | One page: what is chosen, what is still missing, the total, what is bought and what is left to pay |
| Not to pass the budget | One budget for the whole set, with what is left of it always in view |
| Things we do not search for (carpet, dishes) to count too | Own items: a name and a price |
| To be told what to buy | An interview about the home, then a set chosen by the AI from live prices |

## The interview

It asks about the home and never about litres or kilograms. Go turns answers into sizes (`internal/homeset/rules.go`).

1. **Home:** how many people, how large, are there often guests.
2. **Needs:** each appliance is a must, "if the budget allows", or not needed. Appliances already in the set start as not needed, and what they cost is taken off the budget.
3. **Details:** only for what is wanted: the area to cool, the distance to the television, the sort of vacuum cleaner and stove.
4. **Budget:** three levels summed for exactly these appliances and sizes, or an own amount.
5. **Taste:** Iranian or foreign brands, a brand for any single appliance, what matters, a note. The brands of an appliance are read live when its line is opened. A brand goes before "Iranian or foreign"; when no shop sells it in the size, another is picked and the result says so.

## Who decides what

- **Go decides** the sizes, which products are candidates, whether a "nice to have" fits, and that the total is within the budget. **The AI only picks** among candidates and says why. A pick over the budget is moved to a cheaper candidate.
- If the AI does not answer, Go picks by price target and the page says so.
- Musts that cannot fit give `budget_short` with the least they cost. A thing that is left out is always named, with the reason.
- Listings far below the going price are not candidates: they are mostly toys, car vacuums or parts.
- The AI sees titles only, so it is told not to state energy grades, noise or anything else that a title does not say.

## Saving

- A person can keep up to 20 named lists (their own home, their mother's), each with its own items and budget. One is open at a time: "add" and the interview put things in it, and a picker names it as soon as there are two. A list never named shows as "My home set".
- A guest's lists live in the browser. Signing in adds them to the account's, and from then on each change is saved by itself.
- The browser makes a list's id, so lists can be made before signing in (`home_sets`, key owner and id). Each has a revision: a change made from an old copy is refused, never merged silently. When one list was changed in two places, the user chooses which version stays.
- A deleted list goes from every device, unless it has unsaved changes there: then it is saved again.
- Signing out removes the account's lists from the browser.
- Prices are read again when they are over an hour old. A bought item keeps the price it was bought at.

## API

- `GET /api/home-sets`, `PUT` and `DELETE /api/home-sets/{id}` (signed in); revision 0 adds a list, `set_limit` when there are 20
- `GET /api/appliances/prices?ref=` (up to 24)
- `POST /api/home-set/plan`: sizes and budget levels for the answers; asks no shop and no AI
- `POST /api/home-set/brands`: the brands one wanted appliance is sold of now, with the lowest price
- `POST /api/home-set/suggest`: the chosen set

## Left out

Sharing a list with family, price history, and checking dimensions in the interview (the comparison does that).

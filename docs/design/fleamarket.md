# Flea Market Design

The Flea Market (`party2/lib/free.cgi`) lets players sell Depot items to each other at a fixed price. Commands and observation are owned by code and [OpenAPI](../api/openapi.json). Legacy shows the market only inside the facility, so it has no public projection. Viewing has no cooldown (legacy `act_time = 0`).

- **Listing input**: an item instance ID, or a definition ID that takes the first match as the legacy item name does.
- **Purchase**: the seller's payment is held as a pending remittance with the Home money notice (legacy `send_money`). Legacy leaves your own listings out of the prompt; buying one is rejected with `FLEAMARKET_OWN_LISTING`.
- **Finished listings**: legacy deletes the row; sold and cancelled rows stay stored as records but are not observed.
- **Display number** (`number_select`, `free.cgi:332–366`): the lowest number free among active listings, so a finished listing's number is reused. Commands select a listing by its opaque ID instead.
- **Server-wide capacity lock**: creators serialize on the single-row `fleamarket_capacity_lock` before reading the active listings for the 120-listing ceiling (`$MAX = 120` in `free.cgi`) and the free display number. Locking listing rows cannot do this because `READ COMMITTED` has no gap locks; purchase and cancel only free slots and numbers, so they skip it.
- **Instance enhancement preservation**: a listing escrows the unit's enhancement level, and purchase or cancellation [delivers](depot.md#delivery-capacity-by-caller) an instance with the same level. Legacy rows hold only kind and number, so this is the current instance-preservation contract rather than a legacy rule.
- Listing-time item discovery is owned by [Collection](collection.md#completion-and-induction).

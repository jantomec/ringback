// Tries SpokenName (app/Intents/SpokenName.swift) on names Siri might hear. See README.md.
import Foundation

let names = [
    "webshop · Checkout page redesign",
    "webshop · Search results",
    "ringback · Whole turns",
    "data-pipeline · Nightly import",
    "notes",
    "Café menu · Prices",
]

// What you might say after "Call", and the names it should find.
let cases: [(String, [String])] = [
    ("webshop", ["webshop · Checkout page redesign", "webshop · Search results"]),
    ("web shop", ["webshop · Checkout page redesign", "webshop · Search results"]),
    ("the webshop session", ["webshop · Checkout page redesign", "webshop · Search results"]),
    ("checkout page redesign", ["webshop · Checkout page redesign"]),
    ("checkout", ["webshop · Checkout page redesign"]),
    ("webshop checkout page redesign", ["webshop · Checkout page redesign"]),
    ("search results", ["webshop · Search results"]),
    ("ringback", ["ringback · Whole turns"]),
    ("Ring back", ["ringback · Whole turns"]),
    ("whole turns", ["ringback · Whole turns"]),
    ("data pipeline", ["data-pipeline · Nightly import"]),
    ("nightly import", ["data-pipeline · Nightly import"]),
    ("notes", ["notes"]),
    ("cafe menu", ["Café menu · Prices"]),
    ("prices", ["Café menu · Prices"]),
    ("import", ["data-pipeline · Nightly import"]),
    ("mom", []),
    ("", []),
    ("session", []),
]

var failed = 0
for (said, expected) in cases {
    let found = SpokenName.matches(said, in: names).map { names[$0] }
    let ok = found == expected
    if !ok { failed += 1 }
    print("\(ok ? "ok  " : "FAIL") \"\(said)\" → \(found.isEmpty ? "nothing" : found.joined(separator: " | "))")
}
print("\(cases.count - failed) of \(cases.count) as expected")
exit(failed == 0 ? 0 : 1)

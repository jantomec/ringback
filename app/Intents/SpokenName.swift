import Foundation

/// Finds the session you named to Siri ("Call webshop on Ringback") among the names calls ring
/// with, "project · title" ("webshop · Checkout page redesign"). You may say the project, the
/// title, both, or a part of either, as speech recognition wrote it ("web shop"). Foundation
/// only, so it can be tried on its own (`tools/siri-names`).
enum SpokenName {
    /// The best matches' indices in `names`, in their order; empty when nothing matches.
    /// Several are for Siri to ask which one you meant.
    static func matches(_ spoken: String, in names: [String]) -> [Int] {
        let said = words(spoken)
        guard !said.isEmpty else { return [] }
        let scores = names.map { score(said, $0) }
        guard let best = scores.max(), best > 0 else { return [] }
        return scores.indices.filter { scores[$0] == best }
    }

    /// 3: you said the whole name, the project or the title. 2: you said the start of one, or
    /// words that are all in it. 1: one of your words is in it. 0: none.
    private static func score(_ said: [String], _ name: String) -> Int {
        let parts = name.components(separatedBy: "·").map(words).filter { !$0.isEmpty }
        let whole = parts.flatMap { $0 }
        let saidJoined = said.joined()
        var best = 0
        for part in [whole] + parts {
            let joined = part.joined()
            if saidJoined == joined { return 3 }
            if joined.hasPrefix(saidJoined) || said.allSatisfy(part.contains) { best = max(best, 2) }
        }
        if best == 0 && said.contains(where: { $0.count >= 3 && whole.contains($0) }) { best = 1 }
        return best
    }

    /// Lowercase words without accents or punctuation, and without the words that say what
    /// it is rather than which one ("the webshop session").
    static func words(_ text: String) -> [String] {
        let folded = text.folding(options: [.caseInsensitive, .diacriticInsensitive, .widthInsensitive], locale: nil)
        let spaced = String(folded.unicodeScalars.map { CharacterSet.alphanumerics.contains($0) ? Character($0) : " " })
        return spaced.split(separator: " ").map(String.init).filter { !filler.contains($0) }
    }

    private static let filler: Set<String> = ["the", "a", "an", "my", "session", "project"]
}

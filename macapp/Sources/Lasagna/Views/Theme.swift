import SwiftUI

/// The app's spacing and type, in one place so every view lines up.
enum Theme {
    static let tiny: CGFloat = 4
    static let small: CGFloat = 8
    static let medium: CGFloat = 12
    static let large: CGFloat = 16
    static let corner: CGFloat = 8

    /// A section title in the details panel and Settings.
    static let sectionTitle = Font.caption.weight(.semibold)
    static let meta = Font.caption
    static let mono = Font.system(.caption, design: .monospaced)
}

/// A card's surface: a tinted fill and a hairline in the same tint, which
/// reads in light and dark alike.
struct CardStyle: ViewModifier {
    var tint: Color = .orange

    func body(content: Content) -> some View {
        content
            .padding(Theme.medium)
            .background(tint.opacity(0.08), in: RoundedRectangle(cornerRadius: Theme.corner + 2))
            .overlay(RoundedRectangle(cornerRadius: Theme.corner + 2).strokeBorder(tint.opacity(0.35)))
    }
}

extension View {
    func card(_ tint: Color = .orange) -> some View { modifier(CardStyle(tint: tint)) }
}

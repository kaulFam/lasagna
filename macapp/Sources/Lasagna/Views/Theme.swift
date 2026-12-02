import AppKit
import MarkdownUI
import SwiftUI

/// The app's look in one place: a palette that follows light and dark mode,
/// a type scale, spacing, and the small components every view shares. The
/// window draws its own surfaces instead of the system's, so it reads as
/// one product: near-black in dark mode, soft white in light mode, one blue
/// for primary actions, and Lasagna's tomato only for the brand mark.
enum Theme {
    // Spacing.
    static let tiny: CGFloat = 4
    static let small: CGFloat = 8
    static let medium: CGFloat = 12
    static let large: CGFloat = 16
    static let corner: CGFloat = 8

    // Layout.
    static let sidebarWidth: CGFloat = 300
    static let detailsWidth: CGFloat = 280
    static let chatWidth: CGFloat = 736
    static let topBar: CGFloat = 52

    // Type.
    static let sectionTitle = Font.system(size: 11, weight: .semibold)
    static let meta = Font.system(size: 12)
    static let mono = Font.system(size: 12, design: .monospaced)
    static let body = Font.system(size: 14)
    static let title = Font.system(size: 14, weight: .medium)
}

extension Color {
    /// A colour with a value for each appearance, resolved when drawn.
    init(light: NSColor, dark: NSColor) {
        self.init(nsColor: NSColor(name: nil) { a in
            a.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? dark : light
        })
    }

    init(hex: UInt32, alpha: CGFloat = 1) {
        self.init(nsColor: NSColor(hex: hex, alpha: alpha))
    }
}

extension NSColor {
    convenience init(hex: UInt32, alpha: CGFloat = 1) {
        self.init(srgbRed: CGFloat((hex >> 16) & 0xff) / 255, green: CGFloat((hex >> 8) & 0xff) / 255,
                  blue: CGFloat(hex & 0xff) / 255, alpha: alpha)
    }
}

/// The palette. Dark values follow T3 Code's tokens (black canvas, a card a
/// step above it, white hairlines at 8%); light values are zinc.
enum Palette {
    static let canvas = Color(light: NSColor(hex: 0xfcfcfc), dark: NSColor(hex: 0x000000))
    static let sidebar = Color(light: NSColor(hex: 0xf7f7f8), dark: NSColor(hex: 0x0e0e10))
    static let card = Color(light: NSColor(hex: 0xffffff), dark: NSColor(hex: 0x111113))
    static let raised = Color(light: NSColor(hex: 0xf1f1f3), dark: NSColor(hex: 0x1a1a1d))
    static let hover = Color(light: NSColor(hex: 0x000000, alpha: 0.035), dark: NSColor(hex: 0xffffff, alpha: 0.04))
    static let selected = Color(light: NSColor(hex: 0xffffff), dark: NSColor(hex: 0xffffff, alpha: 0.07))
    static let border = Color(light: NSColor(hex: 0xe4e4e7), dark: NSColor(hex: 0xffffff, alpha: 0.08))
    static let input = Color(light: NSColor(hex: 0xd4d4d8), dark: NSColor(hex: 0xffffff, alpha: 0.12))
    static let text = Color(light: NSColor(hex: 0x18181b), dark: NSColor(hex: 0xf4f4f5))
    static let text2 = Color(light: NSColor(hex: 0x3f3f46), dark: NSColor(hex: 0xd4d4d8))
    static let muted = Color(light: NSColor(hex: 0x71717a), dark: NSColor(hex: 0x9f9fa7))
    static let faint = Color(light: NSColor(hex: 0xa1a1aa), dark: NSColor(hex: 0x63636b))
    static let primary = Color(light: NSColor(hex: 0x2f5bd8), dark: NSColor(hex: 0x3b6cf6))
    static let warning = Color(light: NSColor(hex: 0xb45309), dark: NSColor(hex: 0xfbbf24))
    static let success = Color(light: NSColor(hex: 0x047857), dark: NSColor(hex: 0x34d399))
    static let danger = Color(light: NSColor(hex: 0xb91c1c), dark: NSColor(hex: 0xf87171))
    static let dangerSurface = Color(light: NSColor(hex: 0xfef2f2), dark: NSColor(hex: 0x3b1214))
    static let merged = Color(light: NSColor(hex: 0x7c3aed), dark: NSColor(hex: 0xa78bfa))
    /// Build boxes: commands that ran on one, and a work building there.
    static let box = Color(light: NSColor(hex: 0x0f766e), dark: NSColor(hex: 0x2dd4bf))
    static let node = Color(light: NSColor(hex: 0x7c3aed), dark: NSColor(hex: 0xc4b5fd))
    static let brand = Color(hex: 0xe2412b)

    /// A repo badge's colour, steady for each repo name.
    static func repo(_ name: String) -> Color {
        let hues: [UInt32] = [0x2dd4bf, 0x818cf8, 0xf472b6, 0xfbbf24, 0x60a5fa, 0xa3e635, 0xfb923c]
        let sum = name.unicodeScalars.reduce(0) { $0 &+ Int($1.value) }
        return Color(hex: hues[sum % hues.count])
    }
}

/// A rounded surface with a hairline: cards, groups and the composer.
struct Surface: ViewModifier {
    var fill: Color = Palette.card
    var radius: CGFloat = 12
    var stroke: Color = Palette.border

    func body(content: Content) -> some View {
        content
            .background(fill, in: RoundedRectangle(cornerRadius: radius, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: radius, style: .continuous).strokeBorder(stroke))
    }
}

extension View {
    func surface(_ fill: Color = Palette.card, radius: CGFloat = 12, stroke: Color = Palette.border) -> some View {
        modifier(Surface(fill: fill, radius: radius, stroke: stroke))
    }

    /// The old card call: a raised surface with padding.
    func card(_ tint: Color = Palette.warning) -> some View {
        padding(Theme.medium).surface(Palette.card, radius: 14)
    }
}

/// A repo's two-letter mark, in a colour of its own.
struct RepoBadge: View {
    let name: String
    var size: CGFloat = 16

    var body: some View {
        Text(WorkRow.initials(name))
            .font(.system(size: size * 0.5, weight: .bold, design: .rounded))
            .foregroundStyle(Palette.repo(name))
            .frame(width: size, height: size)
            .background(Palette.repo(name).opacity(0.16), in: RoundedRectangle(cornerRadius: 4, style: .continuous))
    }
}

/// A borderless icon button with a hover fill.
struct IconButton: View {
    let symbol: String
    var help = ""
    var active = false
    let action: () -> Void
    @State private var hovering = false

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: 13, weight: .medium))
                .foregroundStyle(active ? Palette.text : Palette.muted)
                .frame(width: 28, height: 28)
                .background(hovering || active ? Palette.hover : .clear, in: RoundedRectangle(cornerRadius: 7))
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help(help)
    }
}

/// Buttons in the app's own style.
struct LasagnaButton: ButtonStyle {
    enum Kind { case primary, secondary, danger, quiet }
    var kind: Kind = .secondary
    var full = false

    func makeBody(configuration: Configuration) -> some View {
        Styled(style: self, configuration: configuration)
    }

    /// A view, so it can read whether the button is enabled: a disabled
    /// one is dimmed.
    private struct Styled: View {
        let style: LasagnaButton
        let configuration: Configuration
        @Environment(\.isEnabled) private var enabled

        var body: some View {
            style.label(configuration).opacity(enabled ? 1 : 0.45)
        }
    }

    private func label(_ configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size: 13, weight: .semibold))
            .lineLimit(1)
            .padding(.horizontal, 14)
            .frame(height: 32)
            .frame(maxWidth: full ? .infinity : nil)
            .foregroundStyle(foreground)
            .background(background.opacity(configuration.isPressed ? 0.8 : 1),
                        in: RoundedRectangle(cornerRadius: 9, style: .continuous))
            .overlay {
                if kind == .secondary {
                    RoundedRectangle(cornerRadius: 9, style: .continuous).strokeBorder(Palette.input)
                }
            }
            .contentShape(Rectangle())
    }

    private var foreground: Color {
        switch kind {
        case .primary: .white
        case .secondary: Palette.text
        case .danger: Palette.danger
        case .quiet: Palette.muted
        }
    }

    private var background: Color {
        switch kind {
        case .primary: Palette.primary
        case .secondary: Palette.card
        case .danger: Palette.dangerSurface
        case .quiet: .clear
        }
    }
}

/// A small label above a group: "Pull requests".
struct SectionLabel: View {
    let text: String

    var body: some View {
        Text(text)
            .font(.system(size: 12, weight: .medium))
            .foregroundStyle(Palette.muted)
    }
}

extension MarkdownUI.Theme {
    /// Agent replies: the app's type and colours, hairline tables, quiet
    /// code. No backgrounds of its own, so it sits on the canvas.
    static let lasagna = MarkdownUI.Theme()
        .text {
            ForegroundColor(Palette.text)
            FontSize(14)
        }
        .code {
            FontFamilyVariant(.monospaced)
            FontSize(.em(0.88))
            ForegroundColor(Palette.text2)
            BackgroundColor(Palette.raised)
        }
        .strong { FontWeight(.semibold) }
        .link { ForegroundColor(Palette.primary) }
        .heading1 { c in c.label.markdownMargin(top: 18, bottom: 8).markdownTextStyle { FontWeight(.semibold); FontSize(.em(1.3)) } }
        .heading2 { c in c.label.markdownMargin(top: 16, bottom: 8).markdownTextStyle { FontWeight(.semibold); FontSize(.em(1.15)) } }
        .heading3 { c in c.label.markdownMargin(top: 14, bottom: 6).markdownTextStyle { FontWeight(.semibold) } }
        .paragraph { c in
            c.label
                .fixedSize(horizontal: false, vertical: true)
                .relativeLineSpacing(.em(0.3))
                .markdownMargin(top: 0, bottom: 12)
        }
        .listItem { c in c.label.markdownMargin(top: .em(0.3)) }
        .blockquote { c in
            HStack(spacing: 0) {
                RoundedRectangle(cornerRadius: 2).fill(Palette.border).frame(width: 3)
                c.label.markdownTextStyle { ForegroundColor(Palette.muted) }.padding(.leading, 12)
            }
            .fixedSize(horizontal: false, vertical: true)
        }
        .codeBlock { c in
            ScrollView(.horizontal) {
                c.label
                    .fixedSize(horizontal: false, vertical: true)
                    .relativeLineSpacing(.em(0.25))
                    .markdownTextStyle {
                        FontFamilyVariant(.monospaced)
                        FontSize(.em(0.86))
                        BackgroundColor(nil)
                    }
                    .padding(14)
            }
            .surface(Palette.card, radius: 10)
            .markdownMargin(top: 0, bottom: 12)
        }
        .table { c in
            c.label
                .fixedSize(horizontal: false, vertical: true)
                .markdownTableBorderStyle(.init(.horizontalBorders, color: Palette.border))
                .markdownTableBackgroundStyle(.alternatingRows(Color.clear, Color.clear))
                .markdownMargin(top: 4, bottom: 14)
        }
        .tableCell { c in
            c.label
                .markdownTextStyle {
                    if c.row == 0 {
                        FontWeight(.semibold)
                        ForegroundColor(Palette.text)
                    } else {
                        ForegroundColor(Palette.text2)
                    }
                    BackgroundColor(nil)
                }
                .fixedSize(horizontal: false, vertical: true)
                .padding(.vertical, 9)
                .padding(.trailing, 24)
                .relativeLineSpacing(.em(0.2))
        }
}

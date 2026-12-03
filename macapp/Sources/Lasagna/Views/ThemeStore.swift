import AppKit
import Observation
import SwiftUI

/// The daemon's themes (GET /appearance): one theme's colours for light or
/// dark, as "#rrggbb" or "#rrggbbaa" by token name, and its terminal's 16
/// colours (none keeps the terminal's own).
struct ThemeColors: Codable, Equatable {
    var colors: [String: String]
    var ansi: [String]?
}

/// One built-in theme, as the daemon serves it.
struct ThemeSpec: Codable, Equatable, Identifiable {
    var id: String
    var name: String
    var about: String?
    var mono: Bool?
    var font: String?
    var square: Bool?
    var bevel: Bool?
    var light: ThemeColors
    var dark: ThemeColors
}

/// GET /appearance: the machine's mode (system, light or dark), its theme,
/// and every theme. An "appearance" event carries the first two only.
struct AppearanceInfo: Codable, Equatable {
    var mode: String
    var theme: String
    var themes: [ThemeSpec]?

    /// Token names are snake_case and must stay so, so this payload is
    /// read without the app's snake-case key conversion (which would also
    /// rename the colour dictionary's keys).
    static func decode(_ data: Data) throws -> AppearanceInfo {
        try JSONDecoder().decode(AppearanceInfo.self, from: data)
    }
}

/// The machine's look, as the daemon last said, and the palette it makes.
///
/// Views never read this directly: Palette's tokens and Theme's traits do.
/// It is @Observable, so a view whose body reads a token (through Palette)
/// depends on `palette`, and SwiftUI redraws just those views when the
/// theme changes, keeping their state. Light and dark are resolved later,
/// when drawn, by each colour's appearance-dependent NSColor, so a mode
/// change only needs NSApp.appearance.
@Observable
final class ThemeStore {
    static let shared = ThemeStore()

    private(set) var themes: [ThemeSpec] = []
    private(set) var mode = "system"
    private(set) var themeID = "lasagna"
    private(set) var palette = ResolvedPalette.lasagna
    private(set) var traits = ThemeTraits()

    @ObservationIgnored private let defaults: UserDefaults?
    static let cacheKey = "appearance"

    init(defaults: UserDefaults? = .standard) {
        self.defaults = defaults
        if let data = defaults?.data(forKey: Self.cacheKey), let a = try? JSONDecoder().decode(AppearanceInfo.self, from: data) {
            apply(a, cache: false)
        }
    }

    var current: ThemeSpec? { themes.first { $0.id == themeID } }

    /// Takes what the daemon said: a full GET /appearance, or an event's
    /// mode and theme (themes kept from before).
    func apply(_ a: AppearanceInfo, cache: Bool = true) {
        if let t = a.themes, !t.isEmpty { themes = t }
        mode = a.mode
        themeID = a.theme
        let spec = current
        let next = spec.map(ResolvedPalette.init(spec:)) ?? .lasagna
        if next != palette { palette = next }
        let tr = ThemeTraits(spec: spec)
        if tr != traits { traits = tr }
        Self.applyMode(mode)
        if cache, let defaults, let data = try? JSONEncoder().encode(AppearanceInfo(mode: mode, theme: themeID, themes: themes)) {
            defaults.set(data, forKey: Self.cacheKey)
        }
    }

    /// System, light or dark: the whole app's appearance, which every
    /// colour resolves against.
    static func applyMode(_ mode: String) {
        guard let app = NSApp else { return }
        let want: NSAppearance? = switch mode {
        case "light": NSAppearance(named: .aqua)
        case "dark": NSAppearance(named: .darkAqua)
        default: nil
        }
        if app.appearance?.name != want?.name { app.appearance = want }
    }
}

/// A theme's style beyond colour.
struct ThemeTraits: Equatable {
    var mono = false
    /// The first family of the theme's font stack this Mac has.
    var family: String?
    var square = false
    var bevel = false

    init() {}

    init(spec: ThemeSpec?) {
        guard let spec, spec.id != "lasagna" else { return }
        mono = spec.mono ?? false
        square = spec.square ?? false
        bevel = spec.bevel ?? false
        family = spec.font.flatMap(Self.installedFamily)
    }

    static func installedFamily(_ stack: String) -> String? {
        let installed = Set(NSFontManager.shared.availableFontFamilies)
        for f in stack.split(separator: ",") {
            let name = f.trimmingCharacters(in: CharacterSet(charactersIn: " \"'"))
            if installed.contains(name) { return name }
        }
        return nil
    }
}

/// Every token's colour, each resolving light or dark when drawn.
struct ResolvedPalette: Equatable {
    var id: String
    var canvas, sidebar, card, raised, hover, selected, border, input: Color
    var text, text2, muted, faint, primary, onPrimary: Color
    var warning, success, danger, dangerSurface, merged, node, box: Color
    var addBG, delBG, selBG, selFG: Color
    /// The title bar, for themes that have one: a colour, or a gradient
    /// to titleBG2, with titleFG text.
    var titleBG, titleBG2, titleFG: Color?
    /// Whether the selected row has its own text colour (sel_fg isn't the
    /// theme's text).
    var customSelection = false
    var terminal: TerminalLook

    static func == (a: ResolvedPalette, b: ResolvedPalette) -> Bool { a.id == b.id && a.terminal == b.terminal }

    /// Lasagna's palette, as the app has always drawn it. It is also what
    /// the app draws with before the daemon answers.
    static let lasagna: ResolvedPalette = {
        let success = Color(light: NSColor(hex: 0x047857), dark: NSColor(hex: 0x34d399))
        let danger = Color(light: NSColor(hex: 0xb91c1c), dark: NSColor(hex: 0xf87171))
        let selected = Color(light: NSColor(hex: 0xffffff), dark: NSColor(hex: 0xffffff, alpha: 0.07))
        let text = Color(light: NSColor(hex: 0x18181b), dark: NSColor(hex: 0xf4f4f5))
        return ResolvedPalette(
            id: "lasagna",
            canvas: Color(light: NSColor(hex: 0xfcfcfc), dark: NSColor(hex: 0x000000)),
            sidebar: Color(light: NSColor(hex: 0xf7f7f8), dark: NSColor(hex: 0x0e0e10)),
            card: Color(light: NSColor(hex: 0xffffff), dark: NSColor(hex: 0x111113)),
            raised: Color(light: NSColor(hex: 0xf1f1f3), dark: NSColor(hex: 0x1a1a1d)),
            hover: Color(light: NSColor(hex: 0x000000, alpha: 0.035), dark: NSColor(hex: 0xffffff, alpha: 0.04)),
            selected: selected,
            border: Color(light: NSColor(hex: 0xe4e4e7), dark: NSColor(hex: 0xffffff, alpha: 0.08)),
            input: Color(light: NSColor(hex: 0xd4d4d8), dark: NSColor(hex: 0xffffff, alpha: 0.12)),
            text: text,
            text2: Color(light: NSColor(hex: 0x3f3f46), dark: NSColor(hex: 0xd4d4d8)),
            muted: Color(light: NSColor(hex: 0x71717a), dark: NSColor(hex: 0x9f9fa7)),
            faint: Color(light: NSColor(hex: 0xa1a1aa), dark: NSColor(hex: 0x63636b)),
            primary: Color(light: NSColor(hex: 0x2f5bd8), dark: NSColor(hex: 0x3b6cf6)),
            onPrimary: .white,
            warning: Color(light: NSColor(hex: 0xb45309), dark: NSColor(hex: 0xfbbf24)),
            success: success,
            danger: danger,
            dangerSurface: Color(light: NSColor(hex: 0xfef2f2), dark: NSColor(hex: 0x3b1214)),
            merged: Color(light: NSColor(hex: 0x7c3aed), dark: NSColor(hex: 0xa78bfa)),
            node: Color(light: NSColor(hex: 0x7c3aed), dark: NSColor(hex: 0xc4b5fd)),
            box: Color(light: NSColor(hex: 0x0f766e), dark: NSColor(hex: 0x2dd4bf)),
            addBG: success.opacity(0.12),
            delBG: danger.opacity(0.12),
            selBG: selected,
            selFG: text,
            terminal: .lasagna)
    }()

    /// A theme from the daemon. Lasagna's own is drawn from the bundled
    /// palette above, so it stays exactly as it was.
    init(spec: ThemeSpec) {
        if spec.id == "lasagna" {
            self = .lasagna
            return
        }
        func c(_ k: String) -> Color { Color(nsColor: Self.ns(spec, k) ?? .clear) }
        id = spec.id
        canvas = c("canvas"); sidebar = c("sidebar"); card = c("card"); raised = c("raised")
        hover = c("hover"); selected = c("selected"); border = c("border"); input = c("input")
        text = c("text"); text2 = c("text2"); muted = c("muted"); faint = c("faint")
        primary = c("primary"); onPrimary = c("on_primary")
        warning = c("warning"); success = c("success"); danger = c("danger"); dangerSurface = c("danger_surface")
        merged = c("merged"); node = c("node"); box = c("box")
        addBG = c("add_bg"); delBG = c("del_bg"); selBG = c("sel_bg"); selFG = c("sel_fg")
        titleBG = Self.ns(spec, "title_bg").map { Color(nsColor: $0) }
        titleBG2 = Self.ns(spec, "title_bg2").map { Color(nsColor: $0) }
        titleFG = Self.ns(spec, "title_fg").map { Color(nsColor: $0) }
        customSelection = spec.light.colors["sel_fg"] != spec.light.colors["text"] || spec.dark.colors["sel_fg"] != spec.dark.colors["text"]
        terminal = TerminalLook(spec: spec)
    }

    private init(id: String, canvas: Color, sidebar: Color, card: Color, raised: Color, hover: Color, selected: Color,
                 border: Color, input: Color, text: Color, text2: Color, muted: Color, faint: Color, primary: Color,
                 onPrimary: Color, warning: Color, success: Color, danger: Color, dangerSurface: Color, merged: Color,
                 node: Color, box: Color, addBG: Color, delBG: Color, selBG: Color, selFG: Color, terminal: TerminalLook) {
        self.id = id
        self.canvas = canvas; self.sidebar = sidebar; self.card = card; self.raised = raised; self.hover = hover
        self.selected = selected; self.border = border; self.input = input; self.text = text; self.text2 = text2
        self.muted = muted; self.faint = faint; self.primary = primary; self.onPrimary = onPrimary
        self.warning = warning; self.success = success; self.danger = danger; self.dangerSurface = dangerSurface
        self.merged = merged; self.node = node; self.box = box; self.addBG = addBG; self.delBG = delBG
        self.selBG = selBG; self.selFG = selFG; self.terminal = terminal
    }

    /// A token as an appearance-dependent NSColor; nil when the theme
    /// doesn't set it in either mode.
    static func ns(_ spec: ThemeSpec, _ key: String) -> NSColor? {
        let l = spec.light.colors[key].flatMap(NSColor.init(hexString:))
        let d = spec.dark.colors[key].flatMap(NSColor.init(hexString:))
        guard l != nil || d != nil else { return nil }
        let light = l ?? d!, dark = d ?? l!
        return NSColor(name: nil) { a in a.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? dark : light }
    }
}

/// The terminal's colours for a theme: its background, text, caret and
/// selection, and 16 ANSI colours per mode (nil keeps SwiftTerm's own).
struct TerminalLook: Equatable {
    var id: String
    var background: NSColor
    var foreground: NSColor
    var caret: NSColor?
    var selection: NSColor?
    var ansiLight: [String]?
    var ansiDark: [String]?

    static func == (a: TerminalLook, b: TerminalLook) -> Bool { a.id == b.id }

    /// The terminal sits on the same card as the rest of the app.
    static let lasagna = TerminalLook(
        id: "lasagna",
        background: NSColor(name: nil) { a in
            a.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? NSColor(hex: 0x111113) : NSColor(hex: 0xffffff)
        },
        foreground: NSColor(name: nil) { a in
            a.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? NSColor(hex: 0xe4e4e7) : NSColor(hex: 0x18181b)
        })

    init(id: String, background: NSColor, foreground: NSColor, caret: NSColor? = nil, selection: NSColor? = nil,
         ansiLight: [String]? = nil, ansiDark: [String]? = nil) {
        self.id = id
        self.background = background
        self.foreground = foreground
        self.caret = caret
        self.selection = selection
        self.ansiLight = ansiLight
        self.ansiDark = ansiDark
    }

    init(spec: ThemeSpec) {
        self.init(id: spec.id,
                  background: ResolvedPalette.ns(spec, "term_bg") ?? TerminalLook.lasagna.background,
                  foreground: ResolvedPalette.ns(spec, "term_fg") ?? TerminalLook.lasagna.foreground,
                  caret: ResolvedPalette.ns(spec, "term_cursor"),
                  selection: ResolvedPalette.ns(spec, "term_selection"),
                  ansiLight: spec.light.ansi?.count == 16 ? spec.light.ansi : nil,
                  ansiDark: spec.dark.ansi?.count == 16 ? spec.dark.ansi : nil)
    }
}

extension NSColor {
    /// "#rrggbb" or "#rrggbbaa".
    convenience init?(hexString: String) {
        var s = hexString.trimmingCharacters(in: .whitespaces)
        if s.hasPrefix("#") { s.removeFirst() }
        guard s.count == 6 || s.count == 8, let v = UInt64(s, radix: 16) else { return nil }
        if s.count == 8 {
            self.init(hex: UInt32(v >> 8), alpha: CGFloat(v & 0xff) / 255)
        } else {
            self.init(hex: UInt32(v))
        }
    }
}

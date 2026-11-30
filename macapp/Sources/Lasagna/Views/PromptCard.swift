import SwiftUI

/// The dialog the agent's screen shows, pinned above the composer: a
/// permission's options as buttons (the first the default, 1 to 9 choose),
/// or a question's options, with checkboxes for a multi-select and a field
/// for a typed answer.
struct PromptCard: View {
    @Environment(AppStore.self) private var store
    let work: Work
    let prompt: Prompt
    @State private var ticked: Set<String> = []
    @State private var other = ""
    @State private var reply = ""
    @FocusState private var focused: Bool

    var options: [PromptOption] { prompt.options ?? [] }

    var body: some View {
        VStack(alignment: .leading, spacing: Theme.small) {
            header
            if prompt.kind == PromptKind.permission {
                permission
            } else {
                question
            }
        }
        .card()
        .padding(.horizontal, Theme.medium)
        .padding(.top, Theme.small)
        .disabled(work.isOffline)
        // Focused, so its number keys answer it; the composer is off.
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onAppear {
            ticked = Set(options.filter { $0.checked == true }.map(\.key))
            focused = true
        }
        .onChange(of: prompt.seen) { ticked = Set(options.filter { $0.checked == true }.map(\.key)) }
        .onKeyPress(characters: .decimalDigits) { press in
            guard prompt.kind == PromptKind.permission || prompt.multi != true,
                  options.contains(where: { $0.key == press.characters }) else { return .ignored }
            store.answer(work.id, choose: press.characters)
            return .handled
        }
    }

    @ViewBuilder private var header: some View {
        HStack(spacing: 6) {
            Image(systemName: prompt.kind == PromptKind.permission ? "hand.raised.fill" : "questionmark.bubble.fill")
                .foregroundStyle(.orange)
            if prompt.kind == PromptKind.permission {
                Text(prompt.tool.map { $0.isEmpty ? "Permission" : $0 } ?? "Permission").font(.headline)
            }
            if let s = prompt.subagent, !s.isEmpty {
                Text("from the \(s) agent").font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            Button("Answer in the terminal") { store.showTerminal = true }
                .buttonStyle(.borderless)
                .font(.caption)
        }
        if let q = prompt.prompt, prompt.kind != PromptKind.permission {
            Text(q).font(.headline).textSelection(.enabled)
        }
    }

    @ViewBuilder private var permission: some View {
        if let input = prompt.input, !input.isEmpty {
            ScrollView {
                Text(input)
                    .font(.system(.callout, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(maxHeight: 120)
            .padding(8)
            .background(.background, in: RoundedRectangle(cornerRadius: 6))
        }
        if let q = prompt.prompt { Text(q).foregroundStyle(.secondary) }
        FlowButtons(options: options) { o in
            store.answer(work.id, choose: o.key)
        }
        HStack {
            TextField("Or tell Claude what to do instead", text: $reply)
                .textFieldStyle(.roundedBorder)
                .onSubmit(sendReply)
            Button("Decline and say", action: sendReply)
                .disabled(reply.trimmingCharacters(in: .whitespaces).isEmpty)
        }
    }

    @ViewBuilder private var question: some View {
        if prompt.multi == true {
            ForEach(options, id: \.key) { o in
                Toggle(isOn: Binding(get: { ticked.contains(o.key) },
                                     set: { if $0 { ticked.insert(o.key) } else { ticked.remove(o.key) } })) {
                    OptionLabel(option: o)
                }
                .toggleStyle(.checkbox)
            }
            Button("Submit") {
                store.answer(work.id, choose: options.map(\.key).filter(ticked.contains).joined(separator: ","))
            }
            .keyboardShortcut(.defaultAction)
            .disabled(ticked.isEmpty)
        } else {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(Array(options.enumerated()), id: \.element.key) { i, o in
                    Button { store.answer(work.id, choose: o.key) } label: {
                        OptionLabel(option: o).frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .buttonStyle(.bordered)
                    .modifier(DefaultIf(on: i == 0))
                }
            }
            if prompt.other != nil {
                HStack {
                    TextField("Other…", text: $other)
                        .textFieldStyle(.roundedBorder)
                        .onSubmit(sendOther)
                    Button("Send", action: sendOther)
                        .disabled(other.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }
        }
    }

    private func sendReply() {
        let t = reply.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty else { return }
        store.answer(work.id, text: t)
        reply = ""
    }

    private func sendOther() {
        let t = other.replacingOccurrences(of: "\n", with: " ").trimmingCharacters(in: .whitespaces)
        guard !t.isEmpty else { return }
        store.answer(work.id, text: t)
        other = ""
    }
}

struct OptionLabel: View {
    let option: PromptOption

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            Text("\(option.key). \(option.label)")
            if let d = option.description, !d.isEmpty {
                Text(d).font(.caption).foregroundStyle(.secondary).lineLimit(2)
            }
        }
    }
}

/// A permission's options, the first marked as the default.
struct FlowButtons: View {
    let options: [PromptOption]
    let choose: (PromptOption) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            ForEach(Array(options.enumerated()), id: \.element.key) { i, o in
                Button { choose(o) } label: {
                    Text("\(o.key). \(o.label)").frame(maxWidth: .infinity, alignment: .leading)
                }
                .buttonStyle(.bordered)
                .tint(i == 0 ? .accentColor : nil)
                .modifier(DefaultIf(on: i == 0))
                .help("Press \(o.key)")
            }
        }
    }
}

struct DefaultIf: ViewModifier {
    let on: Bool

    func body(content: Content) -> some View {
        if on {
            content.keyboardShortcut(.defaultAction)
        } else {
            content
        }
    }
}

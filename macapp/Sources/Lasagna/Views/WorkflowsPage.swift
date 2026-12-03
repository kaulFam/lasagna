import SwiftUI

/// A rule being made: from a sentence (with how each part of it mapped) or
/// step by step (empty).
struct NewRuleDraft: Equatable {
    var workflow: Workflow
    var parts: [WorkflowPart] = []
    /// What the daemon said keeps it from being saved.
    var problems: [String] = []
    /// Changed since it was read from the sentence.
    var edited = false
    var saving = false

    static func stepByStep() -> NewRuleDraft {
        var w = Workflow()
        w.name = ""
        return NewRuleDraft(workflow: w, edited: true)
    }

    /// Parts of the sentence Lasagna can't do, until the user changed the
    /// rule themselves.
    var unmapped: [WorkflowPart] { edited ? [] : parts.filter { !$0.mapped } }

    var canSave: Bool { unmapped.isEmpty && RuleText.problems(workflow).isEmpty && (edited || problems.isEmpty) }
}

/// The Workflows page: "when X happens to a work, do Y". A sentence or a
/// step-by-step draft on top, then each rule as a card of pills.
struct WorkflowsPage: View {
    @Environment(AppStore.self) private var store
    @State private var sentence = ""
    @State private var parsing = false
    @State private var draft: NewRuleDraft?
    @State private var parseError: String?
    @FocusState private var typing: Bool

    init(previewDraft: NewRuleDraft? = nil, previewSentence: String = "") {
        _draft = State(initialValue: previewDraft)
        _sentence = State(initialValue: previewSentence)
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                HStack(alignment: .firstTextBaseline, spacing: 12) {
                    Text("Workflows").font(.ui(size: 22, weight: .semibold)).foregroundStyle(Palette.text)
                    Text("When something happens to a work, do something about it.")
                        .font(.ui(size: 13)).foregroundStyle(Palette.muted)
                }
                input
                if let e = parseError {
                    Text(e).font(.ui(size: 12)).foregroundStyle(Palette.danger).textSelection(.enabled)
                }
                if draft != nil {
                    DraftCard(draft: Binding(get: { draft ?? .stepByStep() }, set: { draft = $0 }),
                              catalog: store.catalog,
                              cancel: { draft = nil },
                              save: save)
                }
                VStack(spacing: 10) {
                    ForEach(store.workflows) { w in
                        RuleCard(rule: w, catalog: store.catalog)
                    }
                }
                if store.workflows.isEmpty && draft == nil {
                    EmptyNote(symbol: "bolt", title: "No workflows yet",
                              detail: "Say one above, like “when checks fail, tell the agent to fix them”.")
                        .frame(maxWidth: .infinity)
                }
            }
            .frame(maxWidth: 940, alignment: .leading)
            .padding(.horizontal, 32)
            .padding(.top, 20)
            .padding(.bottom, 32)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.top, Theme.topBar - 20)
        .background(Palette.canvas)
    }

    private var input: some View {
        HStack(spacing: 10) {
            Text("⚡").foregroundStyle(Palette.pasta)
            TextField("", text: $sentence,
                      prompt: Text("New workflow: say it, e.g. when CI fails, tell the agent to fix it").foregroundStyle(Palette.faint))
                .textFieldStyle(.plain)
                .font(.ui(size: 14))
                .foregroundStyle(Palette.text)
                .focused($typing)
                .onSubmit(parse)
                .disabled(parsing)
            if parsing {
                ProgressView().controlSize(.small)
                Text("Checking what Lasagna can do…").font(.ui(size: 12)).foregroundStyle(Palette.muted)
            } else {
                Button("or build it step by step") {
                    parseError = nil
                    draft = .stepByStep()
                }
                .buttonStyle(.plain)
                .font(.ui(size: 12))
                .foregroundStyle(Palette.muted)
            }
        }
        .padding(.horizontal, 14)
        .frame(height: 44)
        .surface(Palette.card, radius: 12, stroke: typing ? Palette.primary : Palette.input)
    }

    private func parse() {
        let s = sentence.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !s.isEmpty, !parsing else { return }
        parsing = true
        parseError = nil
        Task {
            defer { parsing = false }
            do {
                let d = try await store.parseWorkflow(s)
                draft = NewRuleDraft(workflow: d.workflow, parts: d.parts ?? [], problems: d.problems ?? [])
            } catch {
                parseError = "Couldn't read that: " + error.localizedDescription
            }
        }
    }

    private func save() {
        guard var d = draft else { return }
        d.saving = true
        draft = d
        Task {
            do {
                var w = d.workflow
                w.on = true
                try await store.saveWorkflow(w)
                draft = nil
                sentence = ""
            } catch {
                d.saving = false
                d.problems = [error.localizedDescription]
                d.edited = false
                d.parts = []
                draft = d
            }
        }
    }
}

/// A new rule before it's saved: its pills, whether Lasagna can do it (or
/// which part it can't, why, and the closest it can), and its options.
struct DraftCard: View {
    @Binding var draft: NewRuleDraft
    let catalog: WorkflowCatalog
    let cancel: () -> Void
    let save: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 10) {
                Text("⚡").foregroundStyle(Palette.pasta)
                TextField("", text: $draft.workflow.name, prompt: Text("Name it").foregroundStyle(Palette.faint))
                    .textFieldStyle(.plain)
                    .font(.ui(size: 14, weight: .semibold))
                    .foregroundStyle(Palette.text)
                    .frame(maxWidth: 260)
                if let s = draft.workflow.sentence, !s.isEmpty {
                    Text("“\(s)”").font(.ui(size: 12)).foregroundStyle(Palette.muted).lineLimit(1)
                }
                Spacer()
                status
            }
            RuleSentence(rule: Binding(get: { draft.workflow }, set: {
                draft.workflow = $0
                draft.edited = true
            }), catalog: catalog)
            if !draft.unmapped.isEmpty {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(Array(draft.unmapped.enumerated()), id: \.offset) { _, p in
                        unmappedLine(p)
                    }
                }
            } else if draft.edited || draft.parts.isEmpty, !draft.problems.isEmpty {
                ForEach(draft.problems, id: \.self) { p in
                    Text("✗ " + p).font(.ui(size: 12)).foregroundStyle(Palette.danger)
                }
            }
            HStack(spacing: 16) {
                Toggle("Ask me first", isOn: Binding(get: { draft.workflow.asksFirst }, set: { draft.workflow.asksFirst = $0 }))
                Toggle("Once per PR", isOn: $draft.workflow.oncePerPr)
                Spacer()
                Button("Cancel", action: cancel).buttonStyle(LasagnaButton(kind: .quiet))
                Button(draft.saving ? "Saving…" : "Save", action: save)
                    .buttonStyle(LasagnaButton(kind: .primary))
                    .disabled(!draft.canSave || draft.saving)
                    .help(draft.canSave ? "Save it, on" : (RuleText.problems(draft.workflow).first ?? "Fix the part Lasagna can't do first"))
            }
            .toggleStyle(.checkbox)
            .font(.ui(size: 13))
            .foregroundStyle(Palette.text2)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .surface(Palette.card, radius: 12, stroke: Palette.primary.opacity(0.6))
    }

    @ViewBuilder private var status: some View {
        if draft.unmapped.isEmpty && RuleText.problems(draft.workflow).isEmpty && (draft.edited || draft.problems.isEmpty) {
            Text("✓ Lasagna can do this").font(.ui(size: 12, weight: .semibold)).foregroundStyle(Palette.success)
        } else if !draft.parts.isEmpty || !draft.edited {
            Text("filled in below").font(.ui(size: 12)).foregroundStyle(Palette.muted)
        }
    }

    /// "✗ Lasagna doesn't watch Slack. Closest: [New review comments] or
    /// [Changes requested]." A closest option sets it.
    private func unmappedLine(_ p: WorkflowPart) -> some View {
        FlowLayout(spacing: 4, lineSpacing: 4) {
            Text("✗").foregroundStyle(Palette.danger).font(.ui(size: 13, weight: .bold))
            Text(p.reason ?? "Lasagna can't do “\(p.text)”.").foregroundStyle(Palette.text2)
            let closest = p.closest ?? []
            if !closest.isEmpty {
                Text("Closest:").foregroundStyle(Palette.muted)
                ForEach(Array(closest.enumerated()), id: \.offset) { n, c in
                    if n > 0 { Text("or").foregroundStyle(Palette.muted) }
                    Button(c) { use(c) }
                        .buttonStyle(.plain)
                        .foregroundStyle(Palette.primary)
                        .underline()
                }
                Text(".").foregroundStyle(Palette.muted)
            }
        }
        .font(.ui(size: 12))
    }

    private func use(_ label: String) {
        var w = draft.workflow
        if let t = catalog.triggers.first(where: { $0.label == label }) {
            w.trigger = WorkflowTrigger(kind: t.id)
        } else if let a = catalog.actions.first(where: { $0.label == label }) {
            w.actions.append(WorkflowAction(kind: a.id))
        } else if let s = catalog.scopes.first(where: { $0.label == label }) {
            w.scope = WorkflowScope(kind: s.id)
        }
        draft.workflow = w
        draft.edited = true
    }
}

/// A saved rule: its name, when it last ran, ASKS FIRST, its switch, and
/// the rule as pills. Changing a pill shows Cancel and Save.
struct RuleCard: View {
    @Environment(AppStore.self) private var store
    let rule: Workflow
    let catalog: WorkflowCatalog
    @State private var edit: Workflow
    @State private var saving = false
    @State private var problem: String?
    @State private var confirmDelete = false

    init(rule: Workflow, catalog: WorkflowCatalog) {
        self.rule = rule
        self.catalog = catalog
        _edit = State(initialValue: rule)
    }

    private var dirty: Bool { edit.forSaving != rule.forSaving }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 10) {
                Text(rule.name).font(.ui(size: 14, weight: .semibold)).foregroundStyle(rule.on ? Palette.text : Palette.muted)
                Text(RuleText.lastRan(rule.lastRun)).font(.ui(size: 12)).foregroundStyle(Palette.muted).lineLimit(1)
                if edit.asksFirst {
                    Text("ASKS FIRST").font(.ui(size: 11, weight: .bold)).foregroundStyle(Palette.warning)
                }
                Spacer()
                Menu {
                    Toggle("Ask Me First", isOn: Binding(get: { edit.asksFirst }, set: { edit.asksFirst = $0 }))
                    Toggle("Once per PR", isOn: $edit.oncePerPr)
                    Divider()
                    Button("Delete…", role: .destructive) { confirmDelete = true }
                } label: {
                    Image(systemName: "ellipsis").font(.ui(size: 13, weight: .medium)).foregroundStyle(Palette.muted)
                        .frame(width: 24, height: 24)
                }
                .modifier(ThemedMenuStyle())
                .menuIndicator(.hidden)
                .fixedSize()
                OnSwitch(on: rule.on, help: (rule.on ? "Turn off " : "Turn on ") + rule.name) {
                    store.setWorkflowOn(rule, !rule.on)
                }
            }
            RuleSentence(rule: $edit, catalog: catalog)
                .opacity(rule.on || dirty ? 1 : 0.6)
            if let s = rule.sentence, !s.isEmpty, !dirty {
                Text("“\(s)”").font(.ui(size: 11)).foregroundStyle(Palette.faint).lineLimit(1)
            }
            if dirty {
                HStack(spacing: 10) {
                    if let p = problem ?? RuleText.problems(edit).first {
                        Text("✗ " + p).font(.ui(size: 12)).foregroundStyle(Palette.danger)
                    }
                    Spacer()
                    Button("Cancel") {
                        edit = rule
                        problem = nil
                    }
                    .buttonStyle(LasagnaButton(kind: .quiet))
                    Button(saving ? "Saving…" : "Save") { save() }
                        .buttonStyle(LasagnaButton(kind: .primary))
                        .disabled(saving || !RuleText.problems(edit).isEmpty)
                }
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .surface(Palette.card, radius: 12, stroke: dirty ? Palette.primary.opacity(0.6) : Palette.border)
        .onChange(of: rule) { _, new in
            if !saving { edit = new }
        }
        .confirmationDialog("Delete “\(rule.name)”?", isPresented: $confirmDelete) {
            Button("Delete", role: .destructive) { store.deleteWorkflow(rule) }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("It stops running. Works it already ran on keep what it did.")
        }
    }

    private func save() {
        saving = true
        problem = nil
        Task {
            defer { saving = false }
            do {
                try await store.saveWorkflow(edit)
            } catch {
                problem = error.localizedDescription
            }
        }
    }
}

/// "⚡ Workflows  4 on" at the sidebar's foot: opens the Workflows page.
struct WorkflowsButton: View {
    @Environment(AppStore.self) private var store
    @State private var hovering = false

    var body: some View {
        Button { store.openWorkflows() } label: {
            HStack(spacing: 8) {
                Text("⚡").foregroundStyle(Palette.pasta)
                Text("Workflows")
                    .foregroundStyle(store.showWorkflows ? Palette.text : Palette.text2)
                    .fontWeight(store.showWorkflows ? .semibold : .regular)
                Spacer()
                if store.workflowsOn > 0 {
                    Text("\(store.workflowsOn) on").font(.ui(size: 12)).foregroundStyle(Palette.muted)
                }
            }
            .font(.ui(size: 13))
            .padding(.horizontal, 10)
            .frame(height: 30)
            .background(store.showWorkflows ? Palette.selected : hovering ? Palette.hover : .clear,
                        in: RoundedRectangle(cornerRadius: Theme.r(8), style: .continuous))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .help("Workflows: when something happens to a work, do something about it")
    }
}

/// "⚡ 2 workflows" in a work's header: the rules that watch it.
struct WorkflowsChip: View {
    @Environment(AppStore.self) private var store
    let count: Int

    var body: some View {
        Button { store.openWorkflows() } label: {
            HStack(spacing: 4) {
                Text("⚡").foregroundStyle(Palette.pasta)
                Text(count == 1 ? "1 workflow" : "\(count) workflows")
            }
            .font(.ui(size: 12))
            .foregroundStyle(Palette.muted)
            .padding(.horizontal, 7)
            .frame(height: 22)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help("Workflows that watch this work")
        .fixedSize()
    }
}

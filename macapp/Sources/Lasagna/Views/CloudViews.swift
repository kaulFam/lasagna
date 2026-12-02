import AppKit
import SwiftUI

// Cloud machines: machines Lasagna makes at a provider (Daytona for now)
// for builds. No agent runs on them. This file has the provider setup (a
// secure field for the API key), the New machine wizard and the cloud
// machine card.

enum CloudFormat {
    /// "$0.66/h"
    static func hourly(_ p: Double) -> String { String(format: "$%.2f/h", p) }

    /// "$1.23 so far", or "" under a cent.
    static func soFar(_ c: Double) -> String { c < 0.005 ? "" : String(format: "$%.2f so far", c) }

    /// "8 vCPU · 16 GiB · 20 GiB disk"
    static func size(_ b: CloudBox) -> String { "\(b.vcpu) vCPU · \(b.memoryGib) GiB · \(b.diskGib) GiB disk" }

    static func price(_ p: Provider?, vcpu: Int, memoryGib: Int) -> Double {
        guard let p else { return 0 }
        return Double(vcpu) * p.pricePerVcpu + Double(memoryGib) * p.pricePerGibMem
    }
}

/// A size shortcut that fills the CPU and memory fields.
struct SizeShortcut: Hashable {
    let title: String
    let vcpu: Int
    let memoryGib: Int

    static let all = [SizeShortcut(title: "Small", vcpu: 2, memoryGib: 4),
                      SizeShortcut(title: "Medium", vcpu: 4, memoryGib: 8),
                      SizeShortcut(title: "Large", vcpu: 8, memoryGib: 16)]
}

/// The New machine wizard's state, kept apart from its views so it can be
/// tested: the step, the choices so far, and what each step needs before
/// it can go on.
struct NewMachineDraft: Equatable {
    enum Step: Int, CaseIterable {
        case provider, repos, needs, size, review

        var title: String {
            switch self {
            case .provider: "Where"
            case .repos: "Repos"
            case .needs: "Needs"
            case .size: "Size"
            case .review: "Review"
            }
        }
    }

    var step: Step = .provider
    var provider: String?
    var repos: Set<String> = []
    var needs: [Need] = []
    var skipped: Set<String> = []
    var scanned: ScanResult?
    var vcpu = 2
    var memoryGib = 4
    var name = ""
    var autoStopMinutes = 60

    /// The limits the provider allows, or sensible ones when it doesn't say.
    static func maxVCPU(_ p: Provider?) -> Int { max(p?.maxVcpu ?? 16, 1) }
    static func maxMemory(_ p: Provider?) -> Int { max(p?.maxMemoryGib ?? 64, 1) }

    func canContinue(_ providers: [Provider]) -> Bool {
        switch step {
        case .provider: return providers.first { $0.name == provider }?.ready == true
        case .repos: return !repos.isEmpty
        case .needs: return true
        case .size: return vcpu >= 1 && memoryGib >= 1
        case .review: return !name.trimmingCharacters(in: .whitespaces).isEmpty
        }
    }

    /// Takes in a scan: its needs, and its size suggestion, within the
    /// provider's limits.
    mutating func apply(_ scan: ScanResult, provider p: Provider?) {
        scanned = scan
        needs = scan.needs
        skipped = []
        setSize(vcpu: scan.vcpu, memoryGib: scan.memoryGib, provider: p)
        if name.isEmpty { name = Self.suggestedName(Array(repos)) }
    }

    /// Sets the size, kept within the provider's limits.
    mutating func setSize(vcpu: Int, memoryGib: Int, provider p: Provider?) {
        self.vcpu = min(max(vcpu, 1), Self.maxVCPU(p))
        self.memoryGib = min(max(memoryGib, 1), Self.maxMemory(p))
    }

    /// "api-web-box" from the chosen repos.
    static func suggestedName(_ repos: [String]) -> String {
        let parts = repos.sorted().prefix(2)
        return parts.isEmpty ? "build-box" : parts.joined(separator: "-") + "-box"
    }

    func request() -> NewMachineRequest {
        NewMachineRequest(provider: provider ?? "", name: name.trimmingCharacters(in: .whitespaces),
                          repos: repos.sorted(), needs: needs.filter { !skipped.contains($0.id) },
                          vcpu: vcpu, memoryGib: memoryGib, autoStopMinutes: autoStopMinutes)
    }
}

// MARK: - Provider setup

/// Setting up a provider: a link to get a key, a secure field to paste it,
/// Save (the daemon checks it before keeping it), and once connected,
/// Replace key and Remove.
struct ProviderSetupPanel: View {
    @Environment(AppStore.self) private var store
    let provider: Provider
    @State private var key = ""
    @State private var replacing = false
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Circle().fill(dot).frame(width: 8, height: 8)
                Text(provider.title).font(.system(size: 14, weight: .semibold)).foregroundStyle(Palette.text)
                Text(status).font(.system(size: 12)).foregroundStyle(Palette.muted)
                Spacer()
            }
            if provider.configured && !replacing {
                if let account = provider.account, !account.isEmpty {
                    Text("Connected as \(account)").font(.system(size: 12)).foregroundStyle(Palette.muted)
                }
                if let max = provider.maxVcpu, max > 0 {
                    Text("Largest machine allowed: \(max) vCPU, \(provider.maxMemoryGib ?? 0) GiB memory")
                        .font(.system(size: 12)).foregroundStyle(Palette.faint)
                }
                if !provider.ok, let e = provider.error {
                    Text(e).font(.system(size: 12)).foregroundStyle(Palette.danger).textSelection(.enabled)
                }
                if provider.source == "env" {
                    Text("Using the key in \(provider.name.uppercased())_API_KEY. Unset it to use a saved key instead.")
                        .font(.system(size: 12)).foregroundStyle(Palette.muted)
                } else {
                    HStack(spacing: 8) {
                        Button("Replace key") { replacing = true }.buttonStyle(LasagnaButton())
                        Button("Remove") { remove() }.buttonStyle(LasagnaButton(kind: .danger))
                    }
                }
            } else {
                Text("Paste an API key. Lasagna checks it with \(provider.title), then keeps it in ~/.lasagna, readable only by you.")
                    .font(.system(size: 12)).foregroundStyle(Palette.muted)
                    .fixedSize(horizontal: false, vertical: true)
                HStack(spacing: 8) {
                    SecureField("", text: $key, prompt: Text("API key").foregroundStyle(Palette.faint))
                        .lasagnaField()
                        .onSubmit(save)
                    Button(busy ? "Checking…" : "Save", action: save)
                        .buttonStyle(LasagnaButton(kind: .primary))
                        .disabled(busy || key.trimmingCharacters(in: .whitespaces).isEmpty)
                    if replacing {
                        Button("Cancel") { replacing = false; key = "" }.buttonStyle(LasagnaButton())
                    }
                }
                if let url = provider.keyUrl.flatMap(URL.init(string:)) {
                    SwiftUI.Link("Get a key from the \(provider.title) dashboard", destination: url)
                        .font(.system(size: 12))
                }
            }
            if let error {
                Text(error).font(.system(size: 12)).foregroundStyle(Palette.danger).textSelection(.enabled)
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .surface(Palette.canvas, radius: 12)
    }

    private var status: String {
        if !provider.configured { return "Not set up" }
        return provider.ok ? "Connected" : "Key not accepted"
    }

    private var dot: Color {
        if !provider.configured { return Palette.faint }
        return provider.ok ? Palette.success : Palette.warning
    }

    private func save() {
        let k = key.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !k.isEmpty, !busy else { return }
        busy = true
        error = nil
        Task {
            do {
                _ = try await store.client.setProviderKey(provider.name, key: k)
                key = ""
                replacing = false
                await store.refreshProviders()
            } catch {
                self.error = error.localizedDescription
            }
            busy = false
        }
    }

    private func remove() {
        Task {
            do {
                _ = try await store.client.removeProviderKey(provider.name)
                await store.refreshProviders()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

/// Settings > Providers: each cloud provider's setup.
struct ProvidersSettings: View {
    @Environment(AppStore.self) private var store
    var live = true

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                Text("Cloud machines run your builds; no agent runs on them. Lasagna makes them at these providers with your own account.")
                    .font(.system(size: 13)).foregroundStyle(Palette.muted)
                    .fixedSize(horizontal: false, vertical: true)
                if store.providers.isEmpty {
                    ProgressView().frame(maxWidth: .infinity)
                }
                ForEach(store.providers) { p in ProviderSetupPanel(provider: p) }
            }
            .padding(20)
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .task { if live { await store.refreshProviders() } }
    }
}

// MARK: - New machine wizard

/// + New machine: where, which repos, what they need (scanned), how big,
/// and a review with the price, then Create.
struct NewMachineWizard: View {
    @Environment(AppStore.self) private var store
    @State var draft: NewMachineDraft
    var live = true
    let done: (CloudBox?) -> Void
    @State private var repoList: [RepoName] = []
    @State private var scanning = false
    @State private var creating = false
    @State private var error: String?

    init(draft: NewMachineDraft = NewMachineDraft(), repos: [RepoName] = [], live: Bool = true, done: @escaping (CloudBox?) -> Void) {
        _draft = State(initialValue: draft)
        _repoList = State(initialValue: repos)
        self.live = live
        self.done = done
    }

    private var provider: Provider? { store.providers.first { $0.name == draft.provider } }

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            HStack {
                Text("New machine").font(.system(size: 17, weight: .semibold)).foregroundStyle(Palette.text)
                Spacer()
                StepDots(step: draft.step)
            }
            VStack(alignment: .leading, spacing: 12) {
                switch draft.step {
                case .provider: providerStep
                case .repos: reposStep
                case .needs: needsStep
                case .size: sizeStep
                case .review: reviewStep
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            if let error {
                Text(error).font(.system(size: 12)).foregroundStyle(Palette.danger).textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
            HStack(spacing: 8) {
                Button("Cancel") { done(nil) }.buttonStyle(LasagnaButton(kind: .quiet))
                Spacer()
                if draft.step != .provider {
                    Button("Back") { back() }.buttonStyle(LasagnaButton())
                }
                if draft.step == .review {
                    Button(creating ? "Creating…" : "Create machine") { create() }
                        .buttonStyle(LasagnaButton(kind: .primary))
                        .disabled(creating || !draft.canContinue(store.providers))
                } else {
                    Button(scanning ? "Scanning…" : "Continue") { next() }
                        .buttonStyle(LasagnaButton(kind: .primary))
                        .disabled(scanning || !draft.canContinue(store.providers))
                        .keyboardShortcut(.defaultAction)
                }
            }
        }
        .task {
            guard live else { return }
            await store.refreshProviders()
            if draft.provider == nil { draft.provider = store.providers.first(where: \.ready)?.name }
            if let r = try? await store.client.repos() { repoList = r }
        }
    }

    // Where: the providers set up, or how to set one up.
    @ViewBuilder private var providerStep: some View {
        Text("Where should it run?").font(.system(size: 13, weight: .medium)).foregroundStyle(Palette.text2)
        let ready = store.providers.filter(\.ready)
        if ready.isEmpty {
            Text("Set up a provider first. Your key stays on this Mac.")
                .font(.system(size: 12)).foregroundStyle(Palette.muted)
            ForEach(store.providers) { p in ProviderSetupPanel(provider: p) }
        } else {
            HStack(spacing: 8) {
                ForEach(ready) { p in
                    Chip(title: p.title, symbol: "cloud", on: draft.provider == p.name) { draft.provider = p.name }
                }
            }
            if let p = provider, let account = p.account {
                Text("Using \(p.title) as \(account).").font(.system(size: 12)).foregroundStyle(Palette.faint)
            }
        }
    }

    // Repos: which of the work dir's repos it's for.
    @ViewBuilder private var reposStep: some View {
        Text("Which repos will you build there?").font(.system(size: 13, weight: .medium)).foregroundStyle(Palette.text2)
        ScrollView {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(repoList) { r in
                    Button {
                        if draft.repos.contains(r.name) { draft.repos.remove(r.name) } else { draft.repos.insert(r.name) }
                    } label: {
                        HStack(spacing: 10) {
                            Image(systemName: draft.repos.contains(r.name) ? "checkmark.square.fill" : "square")
                                .foregroundStyle(draft.repos.contains(r.name) ? Palette.primary : Palette.muted)
                            RepoBadge(name: r.name)
                            Text(r.name).foregroundStyle(Palette.text)
                            Spacer()
                        }
                        .font(.system(size: 13))
                        .padding(.vertical, 6).padding(.horizontal, 8)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
                if repoList.isEmpty {
                    Text("No repos found in the work dir. Run lasagna setup in it first.")
                        .font(.system(size: 12)).foregroundStyle(Palette.muted)
                }
            }
        }
    }

    // Needs: what the scan found, each one on or off.
    @ViewBuilder private var needsStep: some View {
        Text("It will install these at first boot").font(.system(size: 13, weight: .medium)).foregroundStyle(Palette.text2)
        Text("Read from the repos' version files, package.json, Gradle and compose files. Untick what you don't want.")
            .font(.system(size: 12)).foregroundStyle(Palette.muted)
        ScrollView {
            VStack(alignment: .leading, spacing: 2) {
                ForEach(draft.needs) { n in
                    Toggle(isOn: Binding(get: { !draft.skipped.contains(n.id) },
                                         set: { on in if on { draft.skipped.remove(n.id) } else { draft.skipped.insert(n.id) } })) {
                        HStack(spacing: 8) {
                            Image(systemName: n.kind == "service" ? "server.rack" : "wrench.and.screwdriver")
                                .font(.system(size: 11)).foregroundStyle(Palette.muted).frame(width: 14)
                            Text(n.name + (n.version.map { " \($0)" } ?? "")).foregroundStyle(Palette.text)
                            Text((n.from ?? []).joined(separator: ", ")).foregroundStyle(Palette.faint).lineLimit(1)
                        }
                        .font(.system(size: 13))
                    }
                    .toggleStyle(.checkbox)
                    .padding(.vertical, 4)
                }
                if draft.needs.isEmpty {
                    Text("Nothing to install beyond the base image.").font(.system(size: 12)).foregroundStyle(Palette.muted)
                }
            }
        }
    }

    // Size: CPU and memory, within the provider's limits, with a price.
    @ViewBuilder private var sizeStep: some View {
        Text("How big?").font(.system(size: 13, weight: .medium)).foregroundStyle(Palette.text2)
        if let why = draft.scanned?.why {
            Text("Suggested from the repos: \(why).").font(.system(size: 12)).foregroundStyle(Palette.muted)
        }
        HStack(spacing: 8) {
            ForEach(SizeShortcut.all, id: \.self) { s in
                Chip(title: "\(s.title) · \(s.vcpu) vCPU / \(s.memoryGib) GiB", on: draft.vcpu == s.vcpu && draft.memoryGib == s.memoryGib) {
                    draft.setSize(vcpu: s.vcpu, memoryGib: s.memoryGib, provider: provider)
                }
            }
        }
        VStack(spacing: 12) {
            SizeStepper(label: "CPU", unit: "vCPU", value: $draft.vcpu, range: 1...NewMachineDraft.maxVCPU(provider))
            SizeStepper(label: "Memory", unit: "GiB", value: $draft.memoryGib, range: 1...NewMachineDraft.maxMemory(provider))
        }
        .padding(14)
        .surface(Palette.canvas, radius: 12)
        HStack {
            Text("About \(CloudFormat.hourly(CloudFormat.price(provider, vcpu: draft.vcpu, memoryGib: draft.memoryGib))) while it runs")
                .font(.system(size: 14, weight: .semibold)).foregroundStyle(Palette.text)
            Spacer()
            Text("Disk: 20 GiB").font(.system(size: 12)).foregroundStyle(Palette.faint)
        }
    }

    // Review: name, auto-stop and the price.
    @ViewBuilder private var reviewStep: some View {
        VStack(alignment: .leading, spacing: 12) {
            VStack(alignment: .leading, spacing: 6) {
                SectionLabel(text: "Name")
                TextField("", text: $draft.name, prompt: Text("build-box").foregroundStyle(Palette.faint)).lasagnaField()
            }
            VStack(alignment: .leading, spacing: 8) {
                reviewRow("Where", provider?.title ?? "")
                reviewRow("Repos", draft.repos.sorted().joined(separator: ", "))
                reviewRow("Installs", draft.request().needs.map { $0.name + ($0.version.map { " \($0)" } ?? "") }.joined(separator: ", "))
                reviewRow("Size", "\(draft.vcpu) vCPU · \(draft.memoryGib) GiB memory · 20 GiB disk")
                reviewRow("Cost", "about \(CloudFormat.hourly(CloudFormat.price(provider, vcpu: draft.vcpu, memoryGib: draft.memoryGib))) while it runs")
                HStack {
                    Text("Stops itself after").font(.system(size: 13)).foregroundStyle(Palette.muted).frame(width: 110, alignment: .leading)
                    Picker("", selection: $draft.autoStopMinutes) {
                        Text("15 minutes idle").tag(15)
                        Text("30 minutes idle").tag(30)
                        Text("1 hour idle").tag(60)
                        Text("2 hours idle").tag(120)
                        Text("4 hours idle").tag(240)
                    }
                    .labelsHidden()
                    .fixedSize()
                    Spacer()
                }
            }
            .padding(14)
            .surface(Palette.canvas, radius: 12)
            Text("No agent and no secrets go to the machine. Its tools install at first boot, which takes a few minutes.")
                .font(.system(size: 12)).foregroundStyle(Palette.faint)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private func reviewRow(_ k: String, _ v: String) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Text(k).font(.system(size: 13)).foregroundStyle(Palette.muted).frame(width: 110, alignment: .leading)
            Text(v.isEmpty ? "None" : v).font(.system(size: 13)).foregroundStyle(Palette.text).textSelection(.enabled)
            Spacer()
        }
    }

    private func back() {
        error = nil
        if let prev = NewMachineDraft.Step(rawValue: draft.step.rawValue - 1) { draft.step = prev }
    }

    private func next() {
        error = nil
        if draft.step == .repos {
            scanning = true
            Task {
                do {
                    let scan = try await store.client.scan(repos: draft.repos.sorted())
                    draft.apply(scan, provider: provider)
                    draft.step = .needs
                } catch {
                    self.error = error.localizedDescription
                }
                scanning = false
            }
            return
        }
        if let n = NewMachineDraft.Step(rawValue: draft.step.rawValue + 1) { draft.step = n }
    }

    private func create() {
        creating = true
        error = nil
        Task {
            do {
                let box = try await store.client.newMachine(draft.request())
                await store.refreshMachines()
                done(box)
            } catch {
                // The provider's own answer, e.g. a size over the plan's limits.
                self.error = error.localizedDescription
            }
            creating = false
        }
    }
}

/// The wizard's steps as dots, the current one lit.
struct StepDots: View {
    let step: NewMachineDraft.Step

    var body: some View {
        HStack(spacing: 10) {
            ForEach(NewMachineDraft.Step.allCases, id: \.self) { s in
                HStack(spacing: 4) {
                    Circle().fill(s.rawValue <= step.rawValue ? Palette.primary : Palette.raised).frame(width: 7, height: 7)
                    Text(s.title).font(.system(size: 11, weight: s == step ? .semibold : .regular))
                        .foregroundStyle(s == step ? Palette.text : Palette.faint)
                }
            }
        }
    }
}

/// A labelled − value + stepper with a slider, for CPU or memory.
struct SizeStepper: View {
    let label: String
    let unit: String
    @Binding var value: Int
    let range: ClosedRange<Int>

    var body: some View {
        HStack(spacing: 12) {
            Text(label).font(.system(size: 13, weight: .medium)).foregroundStyle(Palette.text).frame(width: 70, alignment: .leading)
            Slider(value: Binding(get: { Double(value) }, set: { value = Int($0.rounded()) }),
                   in: Double(range.lowerBound)...Double(max(range.upperBound, range.lowerBound + 1)), step: 1)
            Stepper("", value: $value, in: range).labelsHidden()
            Text("\(value) \(unit)").font(.system(size: 13, weight: .semibold).monospacedDigit())
                .foregroundStyle(Palette.text).frame(width: 70, alignment: .trailing)
        }
    }
}

// MARK: - Cloud machine card

/// A cloud machine in Machines: provider, state, how far it got coming up,
/// size, price and cost so far, and Start, Stop and Destroy.
struct CloudMachineCard: View {
    @Environment(AppStore.self) private var store
    let machine: Machine
    let box: CloudBox
    @State private var confirmDestroy = false
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: "cloud").font(.system(size: 13)).foregroundStyle(Palette.primary)
                Text(machine.name).font(.system(size: 14, weight: .semibold)).foregroundStyle(Palette.text)
                Text(box.provider.capitalized)
                    .font(.system(size: 11, weight: .medium)).foregroundStyle(Palette.muted)
                    .padding(.horizontal, 7).frame(height: 18)
                    .background(Palette.raised, in: Capsule())
                Spacer()
                HStack(spacing: 5) {
                    Circle().fill(stateColor).frame(width: 6, height: 6)
                    Text(stateText)
                }
                .font(.system(size: 12)).foregroundStyle(Palette.muted)
            }
            HStack(spacing: 14) {
                Label(CloudFormat.size(box), systemImage: "cpu")
                Label(CloudFormat.hourly(box.pricePerHour), systemImage: "dollarsign.circle")
                if !CloudFormat.soFar(box.costSoFar).isEmpty {
                    Text(CloudFormat.soFar(box.costSoFar))
                }
                Spacer()
            }
            .font(.system(size: 12)).foregroundStyle(Palette.muted)
            if let repos = box.repos, !repos.isEmpty {
                HStack(spacing: 6) {
                    ForEach(repos, id: \.self) { r in
                        HStack(spacing: 5) { RepoBadge(name: r); Text(r) }
                    }
                    if let m = box.autoStopMinutes {
                        Text("· stops after \(m < 60 ? "\(m) min" : "\(m / 60) h") idle").foregroundStyle(Palette.faint)
                    }
                }
                .font(.system(size: 12)).foregroundStyle(Palette.text2)
            }
            if box.phase == "creating" || box.phase == "installing tools" {
                HStack(spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text(box.phase == "creating" ? "Creating the machine…" : "Installing tools (a few minutes)…")
                        .font(.system(size: 12)).foregroundStyle(Palette.text2)
                }
            }
            if box.phase == "failed" || box.state == "failed" {
                VStack(alignment: .leading, spacing: 6) {
                    Text(box.error ?? "It didn't come up.").font(.system(size: 12)).foregroundStyle(Palette.danger)
                    if let log = box.logTail, !log.isEmpty {
                        ScrollView {
                            Text(log).font(.system(size: 11, design: .monospaced)).foregroundStyle(Palette.text2)
                                .textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading)
                        }
                        .frame(maxHeight: 90)
                        .padding(8)
                        .background(Palette.raised, in: RoundedRectangle(cornerRadius: 8))
                    }
                }
            }
            HStack(spacing: 8) {
                if box.state == "stopped" {
                    Button("Start") { act("start") }.buttonStyle(LasagnaButton())
                } else if box.state == "running" {
                    Button("Stop") { act("stop") }.buttonStyle(LasagnaButton())
                }
                Button("Destroy…") { confirmDestroy = true }.buttonStyle(LasagnaButton(kind: .danger))
                if busy { ProgressView().controlSize(.small) }
                Spacer()
            }
            .disabled(busy)
            if let error {
                Text(error).font(.system(size: 12)).foregroundStyle(Palette.danger).textSelection(.enabled)
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .surface(Palette.canvas, radius: 12)
        .confirmationDialog("Destroy \(machine.name)?", isPresented: $confirmDestroy) {
            Button("Destroy", role: .destructive) { act("delete") }
        } message: {
            Text("The machine and everything on its disk are deleted at \(box.provider.capitalized). Your repos on this Mac aren't touched.")
        }
    }

    private var stateText: String {
        switch box.state {
        case "running":
            if box.phase == "failed" { return "Install failed" }
            return box.phase == "ready" || box.phase == nil ? "Running" : "Coming up"
        case "starting": return "Starting"
        case "stopping": return "Stopping"
        case "stopped": return "Stopped"
        case "failed": return "Failed"
        case "deleting": return "Deleting"
        default: return box.state.capitalized
        }
    }

    private var stateColor: Color {
        switch box.state {
        case "running":
            if box.phase == "failed" { return Palette.danger }
            return box.phase == "ready" || box.phase == nil ? Palette.success : Palette.warning
        case "failed": return Palette.danger
        case "starting", "stopping": return Palette.warning
        default: return Palette.faint
        }
    }

    private func act(_ action: String) {
        busy = true
        error = nil
        Task {
            do {
                try await store.client.cloudMachine(box, action)
                await store.refreshMachines()
            } catch {
                self.error = error.localizedDescription
            }
            busy = false
        }
    }
}

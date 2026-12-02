import SwiftUI

/// Every machine Lasagna can run works on, this Mac first, with how busy
/// it is and how many more agents it has room for. Refreshes while open.
struct MachinesSheet: View {
    @Environment(AppStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    /// Off in previews and snapshots, which show the store as it is.
    var live = true
    /// Set while the New machine wizard is open in the sheet.
    @State var wizard: NewMachineDraft?
    var wizardRepos: [RepoName] = []

    var body: some View {
        Group {
            if let draft = wizard {
                NewMachineWizard(draft: draft, repos: wizardRepos, live: live) { _ in wizard = nil }
                    .padding(22)
                    .frame(width: 640, height: 620)
                    .background(Palette.card)
            } else {
                list
            }
        }
    }

    private var list: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Text("Machines").font(.system(size: 17, weight: .semibold)).foregroundStyle(Palette.text)
                Text("\(store.machines.count)").font(.system(size: 14)).foregroundStyle(Palette.faint)
                Spacer()
                Button {
                    wizard = NewMachineDraft()
                } label: {
                    Label("New machine", systemImage: "plus")
                }
                .buttonStyle(LasagnaButton())
                .help("Make a cloud machine for builds")
                Button("Done") { dismiss() }
                    .buttonStyle(LasagnaButton())
                    .keyboardShortcut(.cancelAction)
            }
            if store.machines.isEmpty {
                EmptyNote(symbol: "desktopcomputer", title: "Reading the machines…",
                          detail: "An older daemon can't say; update it with lasagna update.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    VStack(spacing: 10) {
                        ForEach(store.machines) { m in
                            if let box = m.cloud {
                                CloudMachineCard(machine: m, box: box)
                            } else {
                                MachineCard(machine: m, mainVersion: store.machines.first(where: \.isThis)?.version)
                            }
                        }
                    }
                }
            }
            Text("Room is an estimate from free memory, CPU load and disk. Join another Mac with lasagna node invite, or make a cloud machine for builds.")
                .font(.system(size: 11))
                .foregroundStyle(Palette.faint)
        }
        .padding(22)
        .frame(width: 640, height: 620)
        .background(Palette.card)
        .task {
            guard live else { return }
            while !Task.isCancelled {
                await store.refreshMachines()
                try? await Task.sleep(for: .seconds(4))
            }
        }
    }
}

struct MachineCard: View {
    let machine: Machine
    var mainVersion: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                Image(systemName: machine.isThis ? "laptopcomputer" : "desktopcomputer")
                    .font(.system(size: 13))
                    .foregroundStyle(machine.isThis ? Palette.muted : Palette.node)
                Text(machine.name).font(.system(size: 14, weight: .semibold)).foregroundStyle(Palette.text)
                if machine.isThis {
                    Text("this Mac")
                        .font(.system(size: 11, weight: .medium))
                        .foregroundStyle(Palette.muted)
                        .padding(.horizontal, 7).frame(height: 18)
                        .background(Palette.raised, in: Capsule())
                }
                Spacer()
                HStack(spacing: 5) {
                    Circle().fill(machine.online ? Palette.success : Palette.faint).frame(width: 6, height: 6)
                    Text(machine.online ? "Online" : MachineFormat.seen(machine.lastSeen))
                }
                .font(.system(size: 12))
                .foregroundStyle(Palette.muted)
                if let v = machine.version {
                    Text(v).font(Theme.mono).foregroundStyle(mismatch ? Palette.warning : Palette.faint)
                        .help(mismatch ? "Runs \(v), this Mac runs \(mainVersion ?? "")" : "")
                }
            }
            if let st = machine.stats {
                HStack(spacing: 16) {
                    Meter(label: "CPU", value: min(1, st.load1 / Double(max(st.cores, 1))),
                          detail: String(format: "%.1f load · %d cores", st.load1, st.cores))
                    Meter(label: "Memory", value: st.memTotal > 0 ? Double(st.memUsed) / Double(st.memTotal) : 0,
                          detail: "\(MachineFormat.gb(st.memUsed)) of \(MachineFormat.gb(st.memTotal))")
                    Meter(label: "Disk", value: st.diskTotal > 0 ? 1 - Double(st.diskFree) / Double(st.diskTotal) : 0,
                          detail: "\(MachineFormat.gb(st.diskFree)) free")
                }
                HStack(spacing: 14) {
                    Label("\(st.works ?? 0) works · \(st.working ?? 0) working · \(st.waiting ?? 0) waiting",
                          systemImage: "square.stack.3d.up")
                    if let b = st.battery {
                        Label("\(b.percent)%\(b.onBattery ? " on battery" : "")",
                              systemImage: b.onBattery ? "battery.50" : "powerplug")
                    }
                    Spacer()
                }
                .font(.system(size: 12))
                .foregroundStyle(Palette.muted)
                HStack(spacing: 8) {
                    Circle().fill(RoomHint(st).color).frame(width: 8, height: 8)
                    Text(MachineFormat.room(st)).font(.system(size: 13, weight: .medium)).foregroundStyle(Palette.text)
                    if let r = st.roomReason, !r.isEmpty {
                        Text(r).font(.system(size: 12)).foregroundStyle(Palette.muted)
                    }
                }
            } else {
                Text(machine.online ? "This machine runs an older Lasagna that can't say how busy it is."
                                    : "Offline: its stats come back when it reconnects.")
                    .font(.system(size: 12))
                    .foregroundStyle(Palette.muted)
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .surface(Palette.canvas, radius: 12)
        .opacity(machine.online ? 1 : 0.7)
    }

    private var mismatch: Bool {
        guard let v = machine.version, let main = mainVersion else { return false }
        return !machine.isThis && v != main
    }
}

/// A label, a thin bar and a detail line.
struct Meter: View {
    let label: String
    let value: Double
    let detail: String

    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            Text(label).font(.system(size: 11, weight: .medium)).foregroundStyle(Palette.muted)
            GeometryReader { g in
                ZStack(alignment: .leading) {
                    Capsule().fill(Palette.raised)
                    Capsule().fill(color).frame(width: max(4, g.size.width * min(max(value, 0), 1)))
                }
            }
            .frame(height: 6)
            Text(detail).font(.system(size: 11)).foregroundStyle(Palette.faint).lineLimit(1)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var color: Color {
        value >= 0.9 ? Palette.danger : value >= 0.75 ? Palette.warning : Palette.primary
    }
}

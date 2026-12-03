// swift-tools-version:5.10
import PackageDescription

let package = Package(
    name: "Lasagna",
    platforms: [.macOS(.v14)],
    products: [
        .executable(name: "Lasagna", targets: ["Lasagna"]),
    ],
    dependencies: [
        .package(url: "https://github.com/migueldeicaza/SwiftTerm", exact: "1.99.2"),
        .package(url: "https://github.com/gonzalezreal/swift-markdown-ui", exact: "2.4.1"),
    ],
    targets: [
        .executableTarget(
            name: "Lasagna",
            dependencies: [
                .product(name: "SwiftTerm", package: "SwiftTerm"),
                .product(name: "MarkdownUI", package: "swift-markdown-ui"),
            ],
            path: "Sources/Lasagna"
        ),
        .testTarget(
            name: "LasagnaTests",
            dependencies: ["Lasagna"],
            path: "Tests/LasagnaTests",
            // Read from disk by the tests, not bundled.
            exclude: ["appearance.json"]
        ),
    ]
)

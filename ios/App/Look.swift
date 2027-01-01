import SwiftUI

/// The look shared with Android: the names and values of android/app/src/main/res/values/themes.xml
/// (the GitHub build compares them), and the few pieces every screen is made of (Ui.kt).
enum Palette {
    static let colorPrimary = hex(0xFF8C1A)
    static let colorOnPrimary = hex(0x1F1000)
    static let colorSecondaryContainer = hex(0x3A2C1E)
    static let colorOnSecondaryContainer = hex(0xFFB870)
    static let colorError = hex(0xFF6B5E)
    static let colorSurface = hex(0x101012)
    static let colorOnSurface = hex(0xECEAE7)
    static let colorOnSurfaceVariant = hex(0xABA8A4)
    static let colorSurfaceContainerHighest = hex(0x26262A)
    static let colorOutline = hex(0x6B6966)

    private static func hex(_ rgb: Int) -> Color {
        Color(.sRGB, red: Double(rgb >> 16) / 255, green: Double(rgb >> 8 & 0xFF) / 255, blue: Double(rgb & 0xFF) / 255)
    }
}

struct AppButton: ButtonStyle {
    enum Kind { case filled, tonal, outlined }
    var kind = Kind.outlined
    var wide = true

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.subheadline.weight(.medium))
            .foregroundStyle(text)
            .multilineTextAlignment(.center)
            .padding(.horizontal, 20).padding(.vertical, 8)
            .frame(maxWidth: wide ? .infinity : nil, minHeight: 44)
            .background(fill, in: Capsule())
            .overlay(Capsule().strokeBorder(kind == .outlined ? Palette.colorOutline : Color.clear))
            .contentShape(Capsule())
            .opacity(configuration.isPressed ? 0.6 : 1)
    }

    private var text: Color {
        switch kind {
        case .filled: return Palette.colorOnPrimary
        case .tonal: return Palette.colorOnSecondaryContainer
        case .outlined: return Palette.colorPrimary
        }
    }

    private var fill: Color {
        switch kind {
        case .filled: return Palette.colorPrimary
        case .tonal: return Palette.colorSecondaryContainer
        case .outlined: return .clear
        }
    }
}

struct Header: View {
    let title: String
    init(_ title: String) { self.title = title }

    var body: some View {
        Text(title).font(.subheadline.weight(.medium)).foregroundStyle(Palette.colorPrimary)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(EdgeInsets(top: 16, leading: 4, bottom: 0, trailing: 4))
            .accessibilityAddTraits(.isHeader)
    }
}

struct Note: View {
    let text: String
    init(_ text: String) { self.text = text }

    var body: some View {
        Text(text).font(.footnote).foregroundStyle(Palette.colorOnSurfaceVariant)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 4)
    }
}

extension View {
    func card() -> some View {
        foregroundStyle(Palette.colorOnSurface)
            .background(Palette.colorSurfaceContainerHighest, in: RoundedRectangle(cornerRadius: 12))
    }

    func screen(_ title: String) -> some View {
        #if os(iOS)
        background(Palette.colorSurface).navigationTitle(title).navigationBarTitleDisplayMode(.inline)
        #else
        background(Palette.colorSurface).navigationTitle(title) // the Mac's home/mac takes this file too
        #endif
    }
}

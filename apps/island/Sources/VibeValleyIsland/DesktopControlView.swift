import IslandCore
import SwiftUI

/** The notch stays clear between the status and its separate emergency control. */
struct DesktopControlView: View {
  let control: DesktopControl
  let compact: Bool
  let expanded: Bool
  let height: CGFloat
  let details: () -> Void
  let onOpen: (String) -> Void

  var body: some View {
    let row = control.row
    HStack(spacing: 6) {
      Button(action: details) {
        HStack {
          VStack(alignment: .leading, spacing: 2) {
            Text(compact && (expanded || row.ctaLabel != nil) ? row.doing : row.title)
              .font(.system(size: 11.5, weight: .medium))
              .foregroundStyle(islandCream)
              .lineLimit(1)
            if !compact {
              Text(row.activityDetail)
                .font(.system(size: 10.5))
                .foregroundStyle(islandDim)
                .lineLimit(1)
            }
          }
          if !compact {
            Spacer(minLength: 4)
            Image(systemName: "chevron.right")
              .font(.system(size: 11, weight: .medium))
              .foregroundStyle(islandDim)
          }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .frame(height: height)
        .contentShape(Rectangle())
      }
      .accessibilityLabel(compact ? row.title : control.detailsLabel)
      .accessibilityValue(compact ? "" : row.title + " " + row.activityDetail)
      if compact, let label = row.ctaLabel {
        Button(action: { onOpen(row.issue) }) {
          Text(expanded ? label : control.compactAction)
            .font(.system(size: 11, weight: .semibold))
            .foregroundStyle(control.isStop ? Color.white : islandBarkDark)
            .lineLimit(1)
            .padding(.horizontal, 8)
            .frame(height: 23)
            .background(control.isStop ? islandBerry : islandCream, in: Capsule())
            .frame(height: height)
            .contentShape(Rectangle())
        }
        .fixedSize()
        .accessibilityLabel(label)
        .accessibilityHint(control.actionHint)
      }
    }
    .buttonStyle(.plain)
    .padding(.horizontal, compact ? 8 : 14)
  }
}

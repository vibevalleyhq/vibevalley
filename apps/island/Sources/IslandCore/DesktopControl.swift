/** A control is distinct from a task. Only its explicit action may change desktop input. */
public struct DesktopControl: Equatable, Sendable {
  public static let details = "computer:details"
  public let row: IslandRow
  public let compactAction: String
  public let detailsLabel: String
  public let actionHint: String
  public let isStop: Bool

  public init?(row: IslandRow, in glance: Glance) {
    let zh = IslandPresentation.prefersChinese(for: glance)
    switch row.issue {
    case "computer:stop":
      isStop = true
      compactAction = zh ? "急停" : "Stop"
      actionHint = zh ? "阻止所有会话后续的桌面输入" : "Blocks future desktop input across all sessions"
    case "computer:resume":
      isStop = false
      compactAction = zh ? "解除…" : "Clear…"
      actionHint = zh ? "在主窗口中确认解除急停" : "Opens confirmation in the main window"
    case Self.details:
      isStop = false
      compactAction = ""
      actionHint = ""
    default:
      return nil
    }
    self.row = row
    detailsLabel = zh ? "查看桌面操控详情" : "View desktop control details"
  }
}

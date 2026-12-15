// Lightsoft fork (LIGH-1482): Lightica's "Add Task" widget. It opens the app's
// new-task screen with the title field focused, the same screen the "Add Task"
// shortcut opens (../../quick-add). Built as its own extension target by
// ../plugin.js.
//
// - Home screen, small: the Lightica mark and "Add Task".
// - Lock screen, circular and rectangular: a plus button.
//
// A widget runs in its own process and cannot read the app's Keychain, so the
// link names no workspace: `<app bundle id>://new-task`. The app resolves it to
// the workspace it last had open (`lightsoft/widget/link.ts`). The bundle id
// scheme keeps another installed variant of the app from taking the link.
//
// Source strings are English; ko.lproj translates them.
import AppIntents
import SwiftUI
import WidgetKit

struct LighticaAddTaskEntry: TimelineEntry {
  let date: Date
}

/// The widgets show nothing that changes, so one entry lasts forever.
struct LighticaAddTaskProvider: TimelineProvider {
  func placeholder(in context: Context) -> LighticaAddTaskEntry {
    LighticaAddTaskEntry(date: Date())
  }

  func getSnapshot(in context: Context, completion: @escaping (LighticaAddTaskEntry) -> Void) {
    completion(LighticaAddTaskEntry(date: Date()))
  }

  func getTimeline(
    in context: Context, completion: @escaping (Timeline<LighticaAddTaskEntry>) -> Void
  ) {
    completion(Timeline(entries: [LighticaAddTaskEntry(date: Date())], policy: .never))
  }
}

struct LighticaAddTaskView: View {
  @Environment(\.widgetFamily) private var family

  var body: some View {
    content.widgetURL(LighticaWidgetLink.newTask)
  }

  @ViewBuilder
  private var content: some View {
    switch family {
    case .accessoryCircular:
      ZStack {
        AccessoryWidgetBackground()
        Image(systemName: "plus")
          .font(.system(size: 26, weight: .semibold))
      }
      .accessibilityLabel(Text("Add Task"))
      .widgetBackground(Color.clear)
    case .accessoryRectangular:
      HStack(spacing: 8) {
        Image(systemName: "plus.circle.fill")
          .font(.title)
          .widgetAccentable()
        VStack(alignment: .leading, spacing: 0) {
          Text("Add Task")
            .font(.headline)
          Text(verbatim: "Lightica")
            .font(.caption)
            .foregroundStyle(.secondary)
        }
        Spacer(minLength: 0)
      }
      .widgetBackground(Color.clear)
    default:
      VStack(alignment: .leading, spacing: 0) {
        HStack(spacing: 6) {
          Image("LighticaMark")
            .renderingMode(.template)
            .resizable()
            .scaledToFit()
            .frame(width: 20, height: 20)
          Text(verbatim: "Lightica")
            .font(.subheadline.weight(.semibold))
        }
        Spacer(minLength: 0)
        Image(systemName: "plus.circle.fill")
          .font(.system(size: 44))
          .padding(.bottom, 6)
        Text("Add Task")
          .font(.title3.weight(.bold))
          .lineLimit(1)
          .minimumScaleFactor(0.8)
      }
      .foregroundStyle(.primary)
      .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
      .widgetBackground(Color(uiColor: .systemBackground), padded: true)
    }
  }
}

extension View {
  /// iOS 17 takes the background through containerBackground and adds the
  /// margins itself; iOS 16 draws both here.
  @ViewBuilder
  func widgetBackground<Background: View>(_ background: Background, padded: Bool = false)
    -> some View
  {
    if #available(iOS 17.0, *) {
      containerBackground(for: .widget) { background }
    } else if padded {
      padding().background(background)
    } else {
      self.background(background)
    }
  }
}

struct LighticaAddTaskWidget: Widget {
  var body: some WidgetConfiguration {
    StaticConfiguration(kind: "LighticaAddTask", provider: LighticaAddTaskProvider()) { _ in
      LighticaAddTaskView()
    }
    .configurationDisplayName("Add Task")
    .description("Opens a new task, ready to type.")
    .supportedFamilies([.systemSmall, .accessoryCircular, .accessoryRectangular])
  }
}

@available(iOS 18.0, *)
struct LighticaAddTaskControl: ControlWidget {
  var body: some ControlWidgetConfiguration {
    StaticControlConfiguration(kind: "LighticaAddTaskControl") {
      ControlWidgetButton(action: LighticaControlIntent()) {
        Label("Add Task", systemImage: "plus.circle")
      }
    }
    .displayName("Add Task")
    .description("Opens a new task, ready to type.")
  }
}

@main
struct LighticaWidgets: WidgetBundle {
  var body: some Widget {
    LighticaAddTaskWidget()
    if #available(iOS 18.0, *) {
      LighticaAddTaskControl()
    }
  }
}

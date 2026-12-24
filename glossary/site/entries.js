// Codes are permanent. Requests, links and media files all refer to them.
export const title = "Dotfiles Dashboard Glossary";
export const intro =
  "Use a name or code to ask for changes, like “Make T05 denser.” Each example lists what could change. All names, versions and paths in the pictures are made up.";
// The address differs on each machine that runs the dashboard, so there is nothing to link to.
export const app = { name: "Dotfiles" };

// The part of the interface each example shows, in CSS pixels.
export const size = { width: 480, height: 288 };

// The first letter of each code selects its group.
export const groups = {
  N: "Navigation",
  T: "Tools List",
  D: "Tool Page",
  A: "Actions",
  H: "Health & Settings",
  M: "Messages",
};

// Codes of removed entries. Never give one to something else.
export const retired = [];

export const entries = [
  {
    code: "N01",
    name: "Navigation bar",
    description:
      "The strip at the top of every page. It holds the name, the version, the page links, the search button and the project line.",
    adjustments: [
      ["Position", "Scrolls away with the page now; it could stay at the top."],
      ["Rows", "The project line takes a row of its own; it could move beside the search button."],
    ],
    keywords: "header top bar menu",
  },
  {
    code: "N02",
    name: "Current page link",
    description:
      "The page link with a filled background. It marks which of Home, Health and Settings is open; a tool page marks none.",
    adjustments: [["Marker", "A filled background now; it could be an underline."]],
    keywords: "active tab selected nav item",
  },
  {
    code: "N03",
    name: "Version badge",
    description: "The small grey label beside the name. It shows the version of the running dotfiles command.",
    adjustments: [
      ["Place", "Beside the name now; it could move to Settings."],
      ["Link", "Plain text now; it could open the release notes."],
    ],
    keywords: "release number",
  },
  {
    code: "N04",
    name: "Project line",
    description:
      "The line below the page links that names the loaded configuration. Opening it shows the full path, a copy button and a link to Settings.",
    adjustments: [
      ["Path length", "Shows the last folder and the file; it could show the whole path."],
      ["Place", "A row of the navigation bar on every page; it could show only in Settings."],
    ],
    keywords: "project identity config path disclosure",
  },
  {
    code: "N05",
    name: "Search dialog",
    description:
      "The window that opens from the Search button or with Ctrl+K. It lists tools whose name or binary matches, and highlights the one that Enter opens.",
    adjustments: [
      ["Contents", "Finds tools only; it could also find pages and actions."],
      ["Before typing", "Shows a hint now; it could list recently used tools."],
      ["Width", "Limited to a narrow column in the upper half; it could be wider for long names."],
    ],
    keywords: "command palette quick open launcher ctrl k",
  },
  {
    code: "N06",
    name: "Empty search result",
    description: "The message in the search dialog when no tool matches.",
    adjustments: [["Next step", "Only states the result; it could offer to add a tool."]],
    keywords: "no tools found zero results",
  },
  {
    code: "T01",
    name: "Inventory summary",
    description:
      "The line of totals below the Tools heading: tools, installed tools, tracked files and the size of all binaries.",
    adjustments: [
      ["Figures", "Four totals now; it could add tools that need attention."],
      ["Links", "Plain text now; each total could set the matching filter."],
    ],
    keywords: "stats counters totals",
  },
  {
    code: "T02",
    name: "Filter bar",
    description:
      "The search field and the four menus above the list: installation, method, config root and sort order.",
    adjustments: [
      ["Controls", "A search field and four menus; rarely used ones could move behind a button."],
      ["Stickiness", "Scrolls away with the list now; it could stay on top."],
    ],
    keywords: "search toolbar dropdowns sort",
    note: "One row in a wide window",
  },
  {
    code: "T03",
    name: "Result count",
    description:
      "The number of tools that pass the filters. Reset filters appears at its right while any filter or sort order is set.",
    adjustments: [
      ["Reset button", "Appears at the right only when needed; it could sit in the filter bar all the time."],
    ],
    keywords: "reset filters clear matches",
  },
  {
    code: "T04",
    name: "Health line",
    description:
      "The line above the list with the time of the last health check, the number of findings and a link to the Health page.",
    adjustments: [
      ["Emphasis", "Grey text whatever the result; it could stand out when there are findings."],
      ["Visibility", "Always shown now; it could appear only with findings."],
    ],
    keywords: "health checked findings review",
  },
  {
    code: "T05",
    name: "Tool row",
    description:
      "One tool in the list. It shows the name, installation state, version, method, binaries, last use, health and source, with the actions beside or below them.",
    adjustments: [
      ["Density", "Four or more lines for each tool; it could be one line with the rest on the tool page."],
      ["Actions", "Always shown now; they could appear on hover."],
    ],
    keywords: "list item card entry inventory",
    note: "Actions sit at the right in a wide window",
  },
  {
    code: "T06",
    name: "Source location",
    description: "The line in a tool row that names its configuration file. Opening it shows the full path.",
    adjustments: [
      ["Visibility", "Shown in every row; it could appear only on the tool page."],
      ["Opened content", "Only the full path now; it could offer to open the file."],
    ],
    keywords: "config file path root disclosure",
  },
  {
    code: "T07",
    name: "Last-used note",
    description:
      "The explanation that appears when the list is sorted by last use. It says why missing activity doesn't prove that a tool is unused.",
    adjustments: [["Length", "The whole explanation shows; it could be one sentence with a link to more."]],
    keywords: "usage caveat cleanup unused sort hint",
  },
  {
    code: "T08",
    name: "No matching tools",
    description: "The message in place of the list when no tool passes the filters.",
    adjustments: [
      ["Reset", "Refers to the button above; it could hold its own."],
      ["Position", "Starts at the left edge; it could be centred."],
    ],
    keywords: "empty state zero results filtered",
  },
  {
    code: "T09",
    name: "Activity section",
    description:
      "The closed section at the bottom of the tools list. Opening it shows recently added and recently used tools.",
    adjustments: [
      ["Default state", "Closed on every visit; it could remember being opened."],
      ["Position", "Below the list now; it could sit above it."],
    ],
    keywords: "disclosure recent additions usage",
    note: "The cards sit side by side in a wide window",
  },
  {
    code: "T10",
    name: "Recently Added card",
    description:
      "The newest configuration files, each with its age. The icon before the age tells whether it comes from Git or from the file's modification time.",
    adjustments: [
      ["Order", "Sorted by age only; it could be grouped by day."],
      ["Age icons", "Explained only on hover; they could be left out."],
    ],
    keywords: "new tools git branch disk timestamp",
  },
  {
    code: "T11",
    name: "Most Recently Used card",
    description: "The tools you ran last, with the time since each was used.",
    adjustments: [
      ["Length", "Up to ten tools; it could show them all."],
      ["Time format", "Relative times now; it could show dates."],
    ],
    keywords: "history usage activity",
  },
  {
    code: "T12",
    name: "First-tool guide",
    description:
      "What the tools list shows when no tool is configured: the loaded configuration and the two commands that add a first tool.",
    adjustments: [
      ["Steps", "Both steps show at once; it could reveal the second after the first."],
      ["Commands", "The full path is repeated in each command; it could be shortened."],
    ],
    keywords: "empty state onboarding setup getting started",
  },
  {
    code: "D01",
    name: "Tool header",
    description:
      "The top of a tool page: the name with its status badge, the health note, the time of the last check and the actions.",
    adjustments: [
      ["Stickiness", "Scrolls away with the page; it could stay on top with the actions."],
      ["Health details", "The note and the time of the check take two lines; they could share one."],
    ],
    keywords: "title heading detail",
    note: "Actions sit at the right in a wide window",
  },
  {
    code: "D02",
    name: "Status badge",
    description:
      "The colored label beside the tool's name. It is green for an installed tool and grey for one that isn't installed.",
    adjustments: [
      ["Scope", "Only on the tool page; the rows of the tools list could show it as well."],
      ["States", "Says only whether the tool is installed; it could also say that an update is available."],
    ],
    keywords: "installed pill chip state",
  },
  {
    code: "D03",
    name: "Section links",
    description: "The row of links to the parts of a tool page. The part on screen has a filled background.",
    adjustments: [
      ["Stickiness", "Scrolls away with the page now; it could stay visible."],
      ["Form", "A row of links; it could be a column beside the content."],
    ],
    keywords: "table of contents anchors tabs jump",
  },
  {
    code: "D04",
    name: "Overview panel",
    description:
      "The grid of facts about a tool: method, source, versions, installation date and size, and related tools.",
    adjustments: [
      ["Empty facts", "Missing values show as “Not available”; they could be left out."],
      ["Columns", "Two in a narrow window and three in a wide one; it could be a single list."],
    ],
    keywords: "details metadata properties grid",
  },
  {
    code: "D05",
    name: "Method badge",
    description: "The outlined label that names how a tool is installed. Its icon depends on the method.",
    adjustments: [["Icons", "Each method has its own; methods could be told apart by color as well."]],
    keywords: "install method github release cargo brew chip",
  },
  {
    code: "D06",
    name: "Related tools",
    description:
      "The links under Depends on and Required by in the overview panel. They appear only for tools that need each other.",
    adjustments: [
      ["Status", "Links show only the name; they could show whether that tool is installed."],
      ["Place", "Among the other facts; related tools could have a section of their own."],
    ],
    keywords: "dependencies depends on required by",
  },
  {
    code: "D07",
    name: "Usage section",
    description:
      "The line below the overview panel with the last use of the tool. Opening it lists each binary with its last run.",
    adjustments: [
      ["Default state", "Starts closed; it could start open."],
      ["Detail", "Only the last run of each binary; it could be a chart of runs over time."],
    ],
    keywords: "last used activity shims",
  },
  {
    code: "D08",
    name: "Drift & Declarations card",
    description:
      "The files and blocks a tool declares, compared with what is on disk. It opens with a count of the ones that differ.",
    adjustments: [
      ["Order", "Files keep the order of the declaration; differing ones could come first."],
      ["In-sync files", "Take a full box each; they could shrink to one line."],
    ],
    keywords: "diff sync state changes managed files",
  },
  {
    code: "D09",
    name: "Drift state badge",
    description:
      "The colored label at the right of a declared file. It names the state, such as in sync, local changes or conflict.",
    adjustments: [["Scope", "Shown for each file; the section link could carry the worst state as well."]],
    keywords: "conflict in sync local changes chip",
  },
  {
    code: "D10",
    name: "Change listing",
    description:
      "The differences between the file on disk and the declared one. Lines with a minus are local, and lines with a plus are desired.",
    adjustments: [
      ["Line colors", "All lines look the same now; removed and added ones could be red and green."],
      ["Height", "Scrolls once it is long; it could always show every line."],
    ],
    keywords: "unified diff patch",
  },
  {
    code: "D11",
    name: "Content comparison",
    description:
      "The full contents of the file on disk and of the declared one. It opens from Compare available content below a differing file.",
    adjustments: [
      ["Default state", "Starts closed; it could open for conflicts."],
      ["Marking", "Shows both contents plainly; it could highlight the lines that differ."],
    ],
    keywords: "side by side local desired current",
    note: "Side by side in a wide window",
  },
  {
    code: "D12",
    name: "Files tree",
    description:
      "The files dotfiles tracks for an installed tool, as folders that open and close. A label after each file names its type.",
    adjustments: [
      ["Default state", "All folders start open; deep ones could start closed."],
      ["File actions", "Names only; each file could have a copy button."],
    ],
    keywords: "folders directories tracked shim binary completion",
  },
  {
    code: "D13",
    name: "History timeline",
    description:
      "The recorded file operations of a tool, below its installation date. Each has an icon, the type of file, its age and its path.",
    adjustments: [
      ["Grouping", "Every operation has its own place; operations of one run could be combined."],
      ["Length", "Shows them all; it could show the latest and offer the rest."],
    ],
    keywords: "log operations created linked permissions",
  },
  {
    code: "D14",
    name: "Source card",
    description:
      "The tool's configuration file with colored syntax. It starts closed and has buttons to open the file in VSCode and to copy its path.",
    adjustments: [
      ["Default state", "Starts closed; it could start open."],
      ["Editor", "Opens VSCode only; it could follow the editor you use."],
    ],
    keywords: "code config tool.ts highlight vscode",
  },
  {
    code: "D15",
    name: "README card",
    description: "The project's own README, shown at the bottom of a tool page. It starts closed.",
    adjustments: [
      ["Text size", "Body text is small beside the headings; it could be larger."],
      ["Default state", "Starts closed; it could start open."],
    ],
    keywords: "markdown documentation github",
  },
  {
    code: "D16",
    name: "Unknown tool message",
    description: "What a tool page shows when no configured tool has that name.",
    adjustments: [["Suggestions", "Offers only the way back; it could suggest similar names."]],
    keywords: "tool not found missing",
  },
  {
    code: "D17",
    name: "Changed declarations link",
    description:
      "The link below the section links that counts the declared files that differ. It leads to the drift card and is absent when everything is in sync.",
    adjustments: [
      ["Emphasis", "A plain link now; it could be a colored notice when there is a conflict."],
      ["Place", "Below the section links; the count could move into the Drift link."],
    ],
    keywords: "review changed declarations drift count conflict warning",
  },
  {
    code: "A01",
    name: "Action buttons",
    description:
      "The buttons that change a tool. An installed tool offers a check and an update; any other offers Install.",
    adjustments: [
      ["Emphasis", "The update is filled and the check outlined; it could be the other way round."],
      ["Form", "Two buttons now; they could be one that checks first."],
    ],
    keywords: "install update check for updates",
  },
  {
    code: "A02",
    name: "Action note",
    description:
      "The grey text below the buttons. It explains why an action is missing or works differently for this tool.",
    adjustments: [
      ["Visibility", "The whole reason always shows; it could wait behind an icon."],
      ["Repetition", "Repeated in every row it applies to; the tools list could leave it out."],
    ],
    keywords: "reason disabled unsupported explanation",
  },
  {
    code: "A03",
    name: "More actions",
    description: "The closed section below the buttons that holds Force reinstall and a warning about its effect.",
    adjustments: [
      ["Confirmation", "The warning stands beside the button; it could be a question after pressing it."],
      ["Contents", "Holds only Force reinstall; it could also open the configuration file."],
    ],
    keywords: "force reinstall overflow danger",
  },
  {
    code: "A04",
    name: "Running operation",
    description:
      "The panel that stays at the top of the page while a tool is installed, updated or checked. Its icon turns and the seconds count up.",
    adjustments: [
      ["Position", "A full-width panel at the top; it could be a small one in a corner."],
      ["Progress", "Only the elapsed time; it could show the current step."],
    ],
    keywords: "progress spinner loading elapsed installing",
    clip: true,
  },
  {
    code: "A05",
    name: "Operation results",
    description:
      "The same panel after an operation. It lists every result of this visit, newest first, until each is dismissed.",
    adjustments: [
      ["Lifetime", "Results stay until dismissed; successful ones could disappear."],
      ["Clearing", "Each is dismissed on its own; one button could clear all."],
    ],
    keywords: "complete information update available toast",
  },
  {
    code: "A06",
    name: "Failed operation",
    description: "A result with a red Failed badge and the reason. Unlike other results it offers Retry.",
    adjustments: [
      ["Details", "The full text is closed at first; it could start open for failures."],
      ["Retry", "An outlined button like the others; it could be filled."],
    ],
    keywords: "error retry download",
  },
  {
    code: "A07",
    name: "Trust instruction",
    description:
      "A failed result that asks you to trust a Homebrew tap first. It shows the command to run and a button to copy it.",
    adjustments: [["Next step", "Copies the command only; it could run the install again afterwards."]],
    keywords: "brew tap untrusted copy command",
  },
  {
    code: "H01",
    name: "Health summary",
    description:
      "The top of the Health page: the overall state, the number of checks that need attention, the time of the last check and the recheck button.",
    adjustments: [
      ["State", "Plain text now; it could have an icon and a color."],
      ["Rechecking", "Happens on request; it could repeat on its own."],
    ],
    keywords: "status overall warning healthy",
  },
  {
    code: "H02",
    name: "Health check card",
    description: "One check with its result, a summary and its findings. Cards that need attention are always open.",
    adjustments: [
      ["Result", "Told apart by icon and word; warnings and failures could differ in color."],
      ["Findings", "All of them show; a long list could be shortened."],
    ],
    keywords: "warning failure pass installations registry",
  },
  {
    code: "H03",
    name: "Health finding",
    description:
      "The bordered box for a single problem. It names the tool and the path, says what may go wrong and what to do next.",
    adjustments: [
      ["Repair", "Describes what to do; it could offer the reinstall button itself."],
      ["Length", "Four pieces of text for each finding; the advice could be closed at first."],
    ],
    keywords: "issue problem missing binary unused version",
  },
  {
    code: "H04",
    name: "Diagnostic details",
    description: "The closed list of raw messages at the bottom of a check.",
    adjustments: [["Contents", "Repeats the paths of the findings; it could show only when there are none."]],
    keywords: "log raw output",
  },
  {
    code: "H05",
    name: "Passing checks",
    description: "The closed section at the bottom of the Health page that holds the checks without problems.",
    adjustments: [
      ["Contents", "Each check keeps its full card; it could be one line."],
      ["Default state", "Starts closed; it could start open when everything passes."],
    ],
    keywords: "ok success collapsed",
  },
  {
    code: "H06",
    name: "Health note",
    description:
      "The line in a tool row or header with the health of that tool. When there are findings it is an amber link to them.",
    adjustments: [
      ["Healthy tools", "Say that paths are present; the note could show only for problems."],
      ["Icon", "Text only; it could have a warning sign."],
    ],
    keywords: "needs attention warning link",
  },
  {
    code: "H07",
    name: "Project Paths card",
    description:
      "The body of the Settings page: every folder and file the dashboard was started with, each with a copy button. Nothing here can be edited.",
    adjustments: [
      ["Copy buttons", "Below each path with a full label; they could be an icon beside it."],
      ["Opening", "Paths can only be copied; they could open the folder."],
    ],
    keywords: "settings configuration directories read-only",
  },
  {
    code: "M01",
    name: "Copy confirmation",
    description:
      "The text that appears beside a copy button after it is pressed. It also says when copying isn't possible.",
    adjustments: [
      ["Form", "Text beside the button; the button's own label could change instead."],
      ["Duration", "Stays until the page changes; it could disappear after a moment."],
    ],
    keywords: "clipboard copied button feedback",
  },
  {
    code: "M02",
    name: "Loading notice",
    description: "The bordered line that stands in for content while it is loaded.",
    adjustments: [
      ["Form", "A line of text; it could be an outline of the coming content."],
      ["Delay", "Appears at once; it could wait so that fast loads don't flicker."],
    ],
    keywords: "spinner skeleton placeholder refreshing",
  },
  {
    code: "M03",
    name: "Load error",
    description: "The red-bordered box shown when something can't be loaded. It gives the reason and a Retry button.",
    adjustments: [
      ["Retrying", "Waits for the button; it could try again on its own."],
      ["Reason", "Shows the technical message; it could be closed at first."],
    ],
    keywords: "failure could not be loaded retry",
  },
  {
    code: "M04",
    name: "Outdated data notice",
    description:
      "The load error shown when earlier content is still available. That content stays below it, and an extra line says it may be out of date.",
    adjustments: [
      ["Emphasis", "As strong as a full load error; it could be calmer, since content is still there."],
      ["Age", "Says that the content may be old; it could say how old."],
    ],
    keywords: "stale previously loaded cached",
  },
  {
    code: "M05",
    name: "Page not found",
    description: "What an address without a page shows, with a link back to the tools list.",
    adjustments: [["Help", "Offers one link; it could also offer the search."]],
    keywords: "404 missing route",
  },
];

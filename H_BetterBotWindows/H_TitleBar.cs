using System.ComponentModel;
using System.Drawing.Drawing2D;

namespace H_BetterBot;

/// <summary>What a place on the bar is, in Windows' own hit test numbers.</summary>
public enum H_BarPart { Bar = 2, Minimize = 8, Maximize = 9, Close = 20 }

/// <summary>One of the robot page's own pages, for its link in the bar.</summary>
public sealed record H_PageLink(string Path, string Name, string Icon);

/// <summary>
/// The window's one bar: the robot's name, its page's links, the state, Phones, full screen, the menu and the window
/// buttons. Everywhere else on it the window can be dragged. A narrow window drops words before it drops buttons.
/// </summary>
public sealed class H_TitleBar : Control
{
    const int WM_NCHITTEST = 0x84, HTTRANSPARENT = -1;
    // before scaling to the screen
    const int BarHeight = 48, WindowButtonWidth = 46, LogoSize = 24, Side = 14;
    static readonly H_BarPart[] windowButtons = [H_BarPart.Close, H_BarPart.Maximize, H_BarPart.Minimize];

    public H_BarButton Setup { get; } = new("Set up robot", "robot") { Shown = false };
    public H_BarButton Phones { get; } = new("Phones", "phone");
    public H_BarButton FullScreen { get; } = new("Full screen", "fullscreen") { IconOnly = true, Shown = false };
    public H_BarButton Menu { get; } = new("Menu", "menu") { IconOnly = true };
    readonly List<H_BarButton> links = [];
    readonly ToolTip tips = new();
    readonly Image logo;

    string name = "H Better Bot", state = "";
    Color stateColor = H_Colors.Muted;
    bool showName = true, showState = true, windowActive = true, windowMaximized;
    H_BarPart hovered = H_BarPart.Bar, pressed = H_BarPart.Bar;
    Rectangle nameBox, stateBox;

    public event Action<string>? LinkClicked;

    public H_TitleBar()
    {
        SetStyle(ControlStyles.AllPaintingInWmPaint | ControlStyles.OptimizedDoubleBuffer | ControlStyles.UserPaint | ControlStyles.ResizeRedraw, true);
        BackColor = H_Colors.Surface;
        TabStop = false;
        using (var icon = H_Window.AppIcon(64)) logo = icon.ToBitmap();
        Controls.AddRange([Setup, Phones, FullScreen, Menu]);
        tips.SetToolTip(FullScreen, "Full screen (F11). Esc leaves it.");
        tips.SetToolTip(Menu, "Menu");
    }

    [DesignerSerializationVisibility(DesignerSerializationVisibility.Hidden)]
    public bool WindowActive
    {
        set { windowActive = value; Invalidate(); }
    }

    [DesignerSerializationVisibility(DesignerSerializationVisibility.Hidden)]
    public bool WindowMaximized
    {
        set { windowMaximized = value; Invalidate(); }
    }

    public void SetRobot(string robotName, string robotState, Color color)
    {
        if (name == robotName && state == robotState && stateColor == color) return;
        (name, state, stateColor) = (robotName, robotState, color);
        // painted by hand below; screen readers take a plain control's words from its Text, not from AccessibleName
        Text = state.Length > 0 ? $"{name}, {state}" : name;
        Arrange();
    }

    /// <summary>The links of the robot's page; none while it has none to offer or shows them itself.</summary>
    public void SetLinks(IReadOnlyList<H_PageLink> pages, string? current)
    {
        if (!pages.Select(p => p.Path).SequenceEqual(links.Select(b => (string)b.Tag!)))
        {
            foreach (var old in links) old.Dispose();
            links.Clear();
            foreach (var p in pages)
            {
                var link = new H_BarButton(p.Name, p.Icon) { Tag = p.Path, Quiet = true };
                link.Click += (_, _) => LinkClicked?.Invoke(p.Path);
                links.Add(link);
            }
            Controls.AddRange([.. links]);
        }
        foreach (var link in links) link.Active = (string)link.Tag! == current;
        Arrange();
    }

    // ---------------------------------------------------------------- the window buttons

    public static bool IsWindowButton(H_BarPart part) => windowButtons.Contains(part);

    public H_BarPart PartAt(Point p)
    {
        var fromRight = (Width - 1 - p.X) / LogicalToDeviceUnits(WindowButtonWidth);
        return p.X < Width && fromRight < windowButtons.Length ? windowButtons[fromRight] : H_BarPart.Bar;
    }

    public void Hover(H_BarPart part)
    {
        if (hovered == part) return;
        hovered = part;
        if (part != pressed) pressed = H_BarPart.Bar;
        Invalidate();
    }

    public void Press(H_BarPart part)
    {
        pressed = part;
        Invalidate();
    }

    /// <summary>True when the button let go of is the one that was pressed.</summary>
    public bool Release(H_BarPart part)
    {
        var clicked = pressed == part;
        pressed = H_BarPart.Bar;
        Invalidate();
        return clicked;
    }

    protected override void WndProc(ref Message m)
    {
        base.WndProc(ref m);
        // the window answers for every place on the bar that isn't one of its controls: dragging, the window buttons
        if (m.Msg == WM_NCHITTEST) m.Result = HTTRANSPARENT;
    }

    // ---------------------------------------------------------------- layout

    protected override void OnHandleCreated(EventArgs e)
    {
        base.OnHandleCreated(e);
        Arrange();
    }

    protected override void OnDpiChangedAfterParent(EventArgs e)
    {
        base.OnDpiChangedAfterParent(e);
        Arrange();
    }

    protected override void OnResize(EventArgs e)
    {
        base.OnResize(e);
        Arrange();
    }

    // the robot's name is the user's text: an & in it is an &
    const TextFormatFlags PlainText = TextFormatFlags.NoPadding | TextFormatFlags.NoPrefix;

    Font NameFont() => new("Segoe UI Semibold", Font.Size * 1.05f, Font.Unit);

    /// <summary>Places everything. What doesn't fit goes in this order: the state, the name, the buttons' words.</summary>
    public void Arrange()
    {
        if (!IsHandleCreated) return;
        Func<int, int> px = LogicalToDeviceUnits;
        Height = px(BarHeight);
        using var nameFont = NameFont();
        var nameSize = TextRenderer.MeasureText(name, nameFont, Size.Empty, PlainText);
        var stateSize = TextRenderer.MeasureText(state, Font, Size.Empty, PlainText);
        // full screen is only for the robot's page, but its place stays on the app's own pages: nothing beside it moves
        var tools = new[] { Menu, Phones, FullScreen, Setup }.Where(b => b.Shown || b == FullScreen && links.Count > 0).ToList();
        (showName, showState) = (true, state.Length > 0);
        foreach (var b in links.Append(Phones)) b.IconOnly = false;

        var gap = px(2);
        var afterLogo = px(Side + LogoSize + 10);
        var beforeWindowButtons = Width - px(6 + windowButtons.Length * WindowButtonWidth);
        bool Fits() => afterLogo + (showName ? nameSize.Width + px(Side) : 0) + links.Sum(b => b.PreferredWidth + gap) + px(12)
            + (showState ? px(24) + stateSize.Width : 0) + tools.Sum(b => b.PreferredWidth + gap) <= beforeWindowButtons;
        if (!Fits()) showState = false;
        if (!Fits()) showName = false;
        if (!Fits()) Phones.IconOnly = true;
        if (!Fits()) foreach (var b in links) b.IconOnly = true;

        var x = afterLogo;
        nameBox = new Rectangle(new Point(x, (Height - nameSize.Height) / 2), nameSize);
        if (showName) x = nameBox.Right + px(Side);
        foreach (var b in links)
        {
            Place(b, x);
            x = b.Right + gap;
        }
        x = beforeWindowButtons;
        foreach (var b in tools)
        {
            Place(b, x - b.PreferredWidth);
            x = b.Left - gap;
        }
        stateBox = new Rectangle(new Point(x - px(10) - stateSize.Width, (Height - stateSize.Height) / 2), stateSize);
        foreach (var b in links.Append(Phones)) tips.SetToolTip(b, b.IconOnly ? b.Text : null);
        Invalidate();
    }

    void Place(H_BarButton b, int x)
    {
        var height = LogicalToDeviceUnits(34);
        b.Bounds = new Rectangle(x, (Height - height) / 2, b.PreferredWidth, height);
    }

    // ---------------------------------------------------------------- drawing

    protected override void OnPaint(PaintEventArgs e)
    {
        var g = e.Graphics;
        Func<int, int> px = LogicalToDeviceUnits;
        using (var line = new Pen(H_Colors.Outline)) g.DrawLine(line, 0, Height - 1, Width, Height - 1);

        g.InterpolationMode = InterpolationMode.HighQualityBicubic;
        g.DrawImage(logo, px(Side), (Height - px(LogoSize)) / 2, px(LogoSize), px(LogoSize));
        using var nameFont = NameFont();
        if (showName) TextRenderer.DrawText(g, name, nameFont, nameBox, windowActive ? H_Colors.Text : H_Colors.Muted, PlainText);
        if (showState)
        {
            TextRenderer.DrawText(g, state, Font, stateBox, H_Colors.Muted, PlainText);
            using var dot = new SolidBrush(stateColor);
            g.SmoothingMode = SmoothingMode.AntiAlias;
            g.FillEllipse(dot, stateBox.X - px(14), (Height - px(8)) / 2f, px(8), px(8));
        }
        for (var i = 0; i < windowButtons.Length; i++)
            DrawWindowButton(g, windowButtons[i], new Rectangle(Width - (i + 1) * px(WindowButtonWidth), 0, px(WindowButtonWidth), Height - 1));
    }

    void DrawWindowButton(Graphics g, H_BarPart part, Rectangle box)
    {
        var close = part == H_BarPart.Close;
        var over = hovered == part;
        if (over)
        {
            using var fill = new SolidBrush(close ? H_Colors.Accent : pressed == part ? H_Colors.Outline : H_Colors.Hover);
            g.FillRectangle(fill, box);
        }
        // straight lines of whole pixels: an outline icon this small would blur
        using var pen = new Pen(over || windowActive ? H_Colors.Text : H_Colors.Muted, Math.Max(1, DeviceDpi / 96));
        var size = LogicalToDeviceUnits(10);
        var step = LogicalToDeviceUnits(2);
        var (x, y) = (box.X + (box.Width - size) / 2, box.Y + (box.Height - size) / 2);
        g.SmoothingMode = close ? SmoothingMode.AntiAlias : SmoothingMode.None;
        if (close)
        {
            g.DrawLine(pen, x, y, x + size, y + size);
            g.DrawLine(pen, x + size, y, x, y + size);
        }
        else if (part == H_BarPart.Minimize) g.DrawLine(pen, x, y + size / 2, x + size, y + size / 2);
        else if (!windowMaximized) g.DrawRectangle(pen, x, y, size, size);
        else
        {
            // two windows: of the back one only the corner that shows behind the front one
            g.DrawRectangle(pen, x, y + step, size - step, size - step);
            g.DrawLines(pen, [new Point(x + step, y + step), new Point(x + step, y), new Point(x + size, y), new Point(x + size, y + size - step), new Point(x + size - step, y + size - step)]);
        }
    }

    protected override void Dispose(bool disposing)
    {
        if (disposing)
        {
            logo.Dispose();
            tips.Dispose();
        }
        base.Dispose(disposing);
    }
}

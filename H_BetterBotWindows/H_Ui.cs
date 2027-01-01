using System.ComponentModel;
using System.Drawing.Drawing2D;
using System.Globalization;
using System.Runtime.InteropServices;
using System.Text.RegularExpressions;

namespace H_BetterBot;

/// <summary>The robot page's colors (web/src/app.css), so the window and the page read as one.</summary>
public static class H_Colors
{
    public static readonly Color Background = Color.FromArgb(0x12, 0x12, 0x12);
    public static readonly Color Surface = Color.FromArgb(0x1E, 0x1E, 0x1E);
    public static readonly Color SurfaceHigh = Color.FromArgb(0x2A, 0x2A, 0x2A);
    public static readonly Color Hover = Color.FromArgb(0x33, 0x33, 0x33);
    public static readonly Color Outline = Color.FromArgb(0x3A, 0x3A, 0x3A);
    public static readonly Color Accent = Color.FromArgb(0xE5, 0x39, 0x35);
    public static readonly Color Picked = Color.FromArgb(0x5B, 0x1D, 0x20);
    public static readonly Color Amber = Color.FromArgb(0xF2, 0xB2, 0x4C);
    public static readonly Color Danger = Color.FromArgb(0xFF, 0x52, 0x52);
    public static readonly Color Calm = Color.FromArgb(0xEC, 0xEC, 0xEC);
    public static readonly Color Text = Color.FromArgb(0xF5, 0xF5, 0xF5);
    public static readonly Color Muted = Color.FromArgb(0xA3, 0xA3, 0xA3);

    /// <summary>The state dot's color, the same rule as the phone app.</summary>
    public static Color ForState(H_RobotState? s, bool reachable) =>
        !reachable ? Amber : s?.State switch
        {
            "cleaning" => Accent,
            _ when s?.NeedsAttention == true => Danger,
            "paused" => Amber,
            null => Muted,
            _ => Calm,
        };
}

/// <summary>Draws our outline icons with the same strokes as the page and the phone.</summary>
public static class H_IconPainter
{
    public static void Draw(Graphics g, string icon, RectangleF box, Color color)
    {
        if (!H_Icons.Paths.TryGetValue(icon, out var path)) return;
        using var lines = Read(path);
        using var place = new Matrix(box.Width / 24f, 0, 0, box.Height / 24f, box.X, box.Y);
        lines.Transform(place);
        using var pen = new Pen(color, 1.75f * box.Width / 24f) { StartCap = LineCap.Round, EndCap = LineCap.Round, LineJoin = LineJoin.Round };
        g.SmoothingMode = SmoothingMode.AntiAlias;
        g.DrawPath(pen, lines);
    }

    static GraphicsPath Read(string path)
    {
        var lines = new GraphicsPath();
        var at = PointF.Empty;
        foreach (Match step in Regex.Matches(path, "([MLCZ])([^MLCZ]*)"))
        {
            var n = step.Groups[2].Value.Split(' ', StringSplitOptions.RemoveEmptyEntries).Select(v => float.Parse(v, CultureInfo.InvariantCulture)).ToArray();
            var to = n.Length > 0 ? new PointF(n[^2], n[^1]) : at;
            switch (step.Groups[1].Value)
            {
                case "M": lines.StartFigure(); break;
                case "L": lines.AddLine(at, to); break;
                case "C": lines.AddBezier(at, new PointF(n[0], n[1]), new PointF(n[2], n[3]), to); break;
                case "Z": lines.CloseFigure(); break;
            }
            at = to;
        }
        return lines;
    }
}

/// <summary>A flat button for the window's bars: words, an icon, or both.</summary>
public sealed class H_BarButton : Button
{
    readonly string? icon;
    bool iconOnly, active, shown = true, over, down;

    public H_BarButton(string text, string? icon = null)
    {
        this.icon = icon;
        Text = text;
        AccessibleName = text;
        ForeColor = H_Colors.Text;
        Cursor = Cursors.Hand;
        SetStyle(ControlStyles.AllPaintingInWmPaint | ControlStyles.OptimizedDoubleBuffer | ControlStyles.UserPaint, true);
    }

    [DesignerSerializationVisibility(DesignerSerializationVisibility.Hidden)]
    public bool IconOnly
    {
        get => iconOnly;
        set { iconOnly = value; Invalidate(); }
    }

    /// <summary>The page this button opens is the one that shows.</summary>
    [DesignerSerializationVisibility(DesignerSerializationVisibility.Hidden)]
    public bool Active
    {
        set { active = value; Invalidate(); }
    }

    /// <summary>Whether the bar has this button now. Visible can't tell: it is also false while the bar itself is hidden.</summary>
    [DesignerSerializationVisibility(DesignerSerializationVisibility.Hidden)]
    public bool Shown
    {
        get => shown;
        set => Visible = shown = value;
    }

    /// <summary>A link: gray words until the mouse is on it or its page is open.</summary>
    [DesignerSerializationVisibility(DesignerSerializationVisibility.Hidden)]
    public bool Quiet { get; init; }

    /// <summary>A filled button, for the update strip.</summary>
    [DesignerSerializationVisibility(DesignerSerializationVisibility.Hidden)]
    public bool Filled { get; init; }

    bool HasWords => icon == null || !iconOnly;
    int IconSize => LogicalToDeviceUnits(HasWords ? 17 : 19);
    Size Words => TextRenderer.MeasureText(Text, Font, Size.Empty, TextFormatFlags.NoPadding);
    int Gap => LogicalToDeviceUnits(7);

    public int PreferredWidth => HasWords ? LogicalToDeviceUnits(12) * 2 + (icon != null ? IconSize + Gap : 0) + Words.Width : LogicalToDeviceUnits(40);

    protected override void OnMouseEnter(EventArgs e) { over = true; base.OnMouseEnter(e); }
    protected override void OnMouseLeave(EventArgs e) { over = false; base.OnMouseLeave(e); }
    protected override void OnMouseDown(MouseEventArgs e) { down = true; base.OnMouseDown(e); }
    protected override void OnMouseUp(MouseEventArgs e) { down = false; base.OnMouseUp(e); }

    protected override void OnPaint(PaintEventArgs e)
    {
        var g = e.Graphics;
        g.Clear(Parent!.BackColor);
        g.SmoothingMode = SmoothingMode.AntiAlias;
        var fill = active ? H_Colors.Picked : over ? (down ? H_Colors.Outline : H_Colors.Hover) : Filled ? H_Colors.Hover : Color.Empty;
        if (Filled && over) fill = H_Colors.Outline;
        var box = new RectangleF(0.5f, 0.5f, Width - 1, Height - 1);
        using var shape = new GraphicsPath();
        var round = LogicalToDeviceUnits(Filled ? 12 : 9);
        shape.AddRoundedRectangle(box, new SizeF(round, round));
        if (!fill.IsEmpty)
        {
            using var brush = new SolidBrush(fill);
            g.FillPath(brush, shape);
        }
        // the ring only for somebody on the keyboard
        if (Focused && ShowFocusCues)
        {
            using var ring = new Pen(H_Colors.Text);
            g.DrawPath(ring, shape);
        }
        var color = Quiet && !active && !over ? H_Colors.Muted : ForeColor;
        var words = HasWords ? Words : Size.Empty;
        var x = (Width - words.Width - (icon != null ? IconSize + (HasWords ? Gap : 0) : 0)) / 2;
        if (icon != null)
        {
            H_IconPainter.Draw(g, icon, new RectangleF(x, (Height - IconSize) / 2f, IconSize, IconSize), color);
            x += IconSize + Gap;
        }
        if (HasWords) TextRenderer.DrawText(g, Text, Font, new Point(x, (Height - words.Height) / 2), color, TextFormatFlags.NoPadding);
    }
}

/// <summary>Dark menus for the tray and the menu button.</summary>
public sealed class H_DarkMenuRenderer() : ToolStripProfessionalRenderer(new Table())
{
    sealed class Table : ProfessionalColorTable
    {
        public override Color ToolStripDropDownBackground => H_Colors.SurfaceHigh;
        public override Color ImageMarginGradientBegin => H_Colors.SurfaceHigh;
        public override Color ImageMarginGradientMiddle => H_Colors.SurfaceHigh;
        public override Color ImageMarginGradientEnd => H_Colors.SurfaceHigh;
        public override Color MenuBorder => H_Colors.Outline;
        public override Color MenuItemBorder => H_Colors.Hover;
        public override Color MenuItemSelected => H_Colors.Hover;
        public override Color MenuItemSelectedGradientBegin => H_Colors.Hover;
        public override Color MenuItemSelectedGradientEnd => H_Colors.Hover;
        public override Color SeparatorDark => H_Colors.Outline;
        public override Color SeparatorLight => H_Colors.SurfaceHigh;
        public override Color CheckBackground => H_Colors.Hover;
        public override Color CheckSelectedBackground => H_Colors.Outline;
        public override Color CheckPressedBackground => H_Colors.Outline;
    }

    protected override void OnRenderItemText(ToolStripItemTextRenderEventArgs e)
    {
        e.TextColor = e.Item.Enabled ? H_Colors.Text : H_Colors.Muted;
        base.OnRenderItemText(e);
    }

    protected override void OnRenderArrow(ToolStripArrowRenderEventArgs e)
    {
        e.ArrowColor = H_Colors.Text;
        base.OnRenderArrow(e);
    }

    protected override void OnRenderItemCheck(ToolStripItemImageRenderEventArgs e)
    {
        var r = e.ImageRectangle;
        e.Graphics.SmoothingMode = SmoothingMode.AntiAlias;
        using var pen = new Pen(H_Colors.Text, Math.Max(1.5f, r.Height / 9f));
        e.Graphics.DrawLines(pen, [
            new PointF(r.Left + r.Width * 0.22f, r.Top + r.Height * 0.52f),
            new PointF(r.Left + r.Width * 0.42f, r.Top + r.Height * 0.72f),
            new PointF(r.Left + r.Width * 0.78f, r.Top + r.Height * 0.30f),
        ]);
    }

    /// <summary>A name or a folder as a menu text: a single &amp; would mark a shortcut key.</summary>
    public static string Plain(string text) => text.Replace("&", "&&");

    public static ContextMenuStrip Menu()
    {
        var m = new ContextMenuStrip { Renderer = new H_DarkMenuRenderer(), ShowImageMargin = true, Font = new Font("Segoe UI", 9.75f) };
        m.ForeColor = H_Colors.Text;
        return m;
    }
}

public static class H_Window
{
    [DllImport("dwmapi.dll")]
    static extern int DwmSetWindowAttribute(IntPtr hwnd, int attribute, ref int value, int size);

    /// <summary>The window's thin frame in Windows' dark look (Windows 10 2004 and later; older ones keep a light one).</summary>
    public static void DarkFrame(IntPtr hwnd)
    {
        var on = 1;
        if (DwmSetWindowAttribute(hwnd, 20, ref on, sizeof(int)) != 0)
            DwmSetWindowAttribute(hwnd, 19, ref on, sizeof(int));
    }

    /// <summary>The app icon at the frame closest to [size] (0 = Windows' default size). [tray]: the tray's own icon,
    /// drawn for its small sizes with a thicker outline.</summary>
    public static Icon AppIcon(int size = 0, bool tray = false)
    {
        using var s = typeof(H_Window).Assembly.GetManifestResourceStream(tray ? "H_BetterBotTray.ico" : "H_BetterBotIcon.ico")
            ?? throw new InvalidOperationException("The app icon is missing from this build.");
        return size > 0 ? new Icon(s, size, size) : new Icon(s);
    }

    /// <summary>Opens Explorer on a file's folder with the file selected.</summary>
    public static void ShowInExplorer(string path)
    {
        try { System.Diagnostics.Process.Start("explorer.exe", $"/select,\"{path}\""); }
        catch (System.ComponentModel.Win32Exception) { }
    }

    /// <summary>Opens a web address in the user's browser; Chrome when it is installed and chrome is asked for.</summary>
    public static void OpenOutside(string url, bool chrome = false)
    {
        if (!Uri.TryCreate(url, UriKind.Absolute, out var u) || u.Scheme is not ("http" or "https" or "mailto")) return;
        var exe = chrome ? ChromePath() : null;
        var psi = exe != null
            ? new System.Diagnostics.ProcessStartInfo(exe) { UseShellExecute = false, ArgumentList = { u.AbsoluteUri } }
            : new System.Diagnostics.ProcessStartInfo(u.AbsoluteUri) { UseShellExecute = true };
        try { System.Diagnostics.Process.Start(psi); }
        catch (System.ComponentModel.Win32Exception) { }
    }

    /// <summary>Chrome's path from its App Paths entry, or null when Chrome isn't installed.</summary>
    public static string? ChromePath()
    {
        foreach (var root in new[] { Microsoft.Win32.Registry.CurrentUser, Microsoft.Win32.Registry.LocalMachine })
        {
            using var key = root.OpenSubKey(@"Software\Microsoft\Windows\CurrentVersion\App Paths\chrome.exe");
            if (key?.GetValue(null) is string path && File.Exists(path)) return path;
        }
        return null;
    }
}

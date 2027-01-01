using System.Drawing.Drawing2D;
using System.Runtime.InteropServices;

namespace H_BetterBot;

/// <summary>The icon next to the clock: a small mark for the robot's state, and the right-click menu.</summary>
public sealed partial class H_App
{
    readonly NotifyIcon tray;
    readonly ToolStripMenuItem trayLine = new() { Enabled = false };
    readonly ToolStripMenuItem trayClean = new("Start cleaning");
    readonly ToolStripMenuItem trayDock = new("Dock");
    readonly ToolStripMenuItem trayStartWithWindows = new("Start with Windows");
    Icon? trayIcon;
    string trayMark = "";
    Action? balloonOpens;

    [DllImport("user32.dll")]
    static extern bool DestroyIcon(IntPtr handle);

    NotifyIcon CreateTray()
    {
        var menu = H_DarkMenuRenderer.Menu();
        menu.Items.Add(trayLine);
        menu.Items.Add(new ToolStripSeparator());
        menu.Items.Add("Open", null, (_, _) => OpenWindow());
        trayClean.Click += async (_, _) => await TrayCommandAsync(r => r.StartCleaningAsync(), "The robot didn't start cleaning.");
        trayDock.Click += async (_, _) => await TrayCommandAsync(r => r.DockAsync(), "The robot didn't go to its dock.");
        menu.Items.Add(trayClean);
        menu.Items.Add(trayDock);
        menu.Items.Add(new ToolStripSeparator());
        menu.Items.Add("Check for updates", null, (_, _) => CheckForUpdatesByHand());
        trayStartWithWindows.Click += (_, _) => SetStartWithWindows(!H_StartWithWindows.IsOn);
        menu.Items.Add(trayStartWithWindows);
        menu.Items.Add(new ToolStripSeparator());
        menu.Items.Add("Quit", null, (_, _) => Quit());
        menu.Opening += (_, _) => trayStartWithWindows.Checked = H_StartWithWindows.IsOn;

        var icon = new NotifyIcon { Text = "H Better Bot", ContextMenuStrip = menu, Icon = H_Window.AppIcon(16, tray: true), Visible = true };
        icon.MouseClick += (_, e) =>
        {
            if (e.Button == MouseButtons.Left) OpenWindow();
        };
        icon.BalloonTipClicked += (_, _) =>
        {
            OpenWindow();
            balloonOpens?.Invoke();
            balloonOpens = null;
        };
        RefreshTray("");
#if DEBUG
        if (Environment.GetCommandLineArgs().Contains("--show-tray-menu")) ShowTrayMenuForPicture(menu);
#endif
        return icon;
    }

#if DEBUG
    // Debug builds only (--show-tray-menu), for the README pictures: opens the menu by itself once the robot line is
    // filled in and writes where it is on screen, so the test can photograph it without clicking the taskbar.
    void ShowTrayMenuForPicture(ContextMenuStrip menu)
    {
        var tries = 0;
        var timer = new System.Windows.Forms.Timer { Interval = 1000 };
        timer.Tick += (_, _) =>
        {
            // wait for the robot's line and the Start cleaning item, at most 40 s
            if (!trayClean.Enabled && ++tries < 40) return;
            timer.Dispose();
            var area = Screen.FromControl(form).WorkingArea;
            menu.Show(new Point(area.Right - 40, area.Bottom - 40), ToolStripDropDownDirection.AboveLeft);
            var b = menu.Bounds;
            File.WriteAllText(Path.Combine(H_AppSettings.Folder, "tray-menu.txt"), $"{b.X} {b.Y} {b.Width} {b.Height}");
        };
        timer.Start();
    }
#endif

    void RefreshTray(string line)
    {
        // the constructor builds the tray before the first refresh can run
        if (tray == null) return;
        var name = robot != null ? Title : "H Better Bot";
        trayLine.Text = robot == null ? "No robot yet" : H_DarkMenuRenderer.Plain(line.Length > 0 ? $"{name} · {line}" : name);
        var tip = robot == null ? "H Better Bot" : line.Length > 0 ? $"{name}: {line}" : name;
        tray.Text = tip.Length > 127 ? tip[..127] : tip;

        var ready = robot != null && reachable && robot.Token != null && state != null;
        trayClean.Enabled = ready && state!.State is not ("cleaning" or "returning");
        trayDock.Enabled = ready && !(state!.Docked || state.State == "returning");

        var mark = robot == null ? "" : !reachable ? "amber" : state == null ? "" : state.NeedsAttention ? "warn" :
            state.State switch { "cleaning" => "red", "paused" => "amber", _ => "" };
        if (mark == trayMark && trayIcon != null) return;
        trayMark = mark;
        var old = trayIcon;
        trayIcon = DrawTrayIcon(mark);
        tray.Icon = trayIcon;
        if (old != null)
        {
            DestroyIcon(old.Handle);
            old.Dispose();
        }
    }

    /// <summary>The app icon with a small mark at the bottom right: none, a red dot (cleaning), amber (paused / away), a warning triangle.</summary>
    static Icon DrawTrayIcon(string mark)
    {
        var size = SystemInformation.SmallIconSize.Width;
        using var source = H_Window.AppIcon(size, tray: true);
        using var bmp = new Bitmap(size, size);
        using (var g = Graphics.FromImage(bmp))
        {
            g.SmoothingMode = SmoothingMode.AntiAlias;
            g.DrawIcon(source, new Rectangle(0, 0, size, size));
            var d = size * 0.5f;
            var box = new RectangleF(size - d, size - d, d, d);
            switch (mark)
            {
                case "red":
                case "amber":
                    using (var edge = new SolidBrush(H_Colors.Background))
                        g.FillEllipse(edge, box);
                    using (var fill = new SolidBrush(mark == "red" ? H_Colors.Accent : H_Colors.Amber))
                        g.FillEllipse(fill, RectangleF.Inflate(box, -size * 0.06f, -size * 0.06f));
                    break;
                case "warn":
                    var t = new[] { new PointF(box.Left + d / 2, box.Top), new PointF(box.Right, box.Bottom), new PointF(box.Left, box.Bottom) };
                    using (var fill = new SolidBrush(H_Colors.Amber))
                        g.FillPolygon(fill, t);
                    using (var pen = new Pen(H_Colors.Background, Math.Max(1f, size / 16f)))
                    {
                        g.DrawLine(pen, box.Left + d / 2, box.Top + d * 0.35f, box.Left + d / 2, box.Top + d * 0.68f);
                        g.DrawLine(pen, box.Left + d / 2, box.Top + d * 0.78f, box.Left + d / 2, box.Top + d * 0.86f);
                    }
                    break;
            }
        }
        return Icon.FromHandle(bmp.GetHicon());
    }

    async Task TrayCommandAsync(Func<H_RobotClient, Task> command, string failed)
    {
        if (robot == null) return;
        try
        {
            await command(robot);
            await Task.Delay(1500);
            await PollAsync();
        }
        catch (H_RobotException e)
        {
            Announce($"{failed} {e.Message}");
        }
    }

    /// <summary>A Windows notice from the tray icon. A click on it opens the window, then what [opens] adds.</summary>
    void Announce(string text, Action? opens = null)
    {
        balloonOpens = opens;
        tray.ShowBalloonTip(6000, "H Better Bot", text, ToolTipIcon.None);
    }
}

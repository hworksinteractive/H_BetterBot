using System.ComponentModel;
using System.Runtime.InteropServices;
using System.Text.Json;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace H_BetterBot;

/// <summary>
/// The window: one bar over the robot's own page. The app's own pages (find, phones, set up, updates) are a second,
/// separate web view served from inside the exe; only that one may talk to the app. The robot's page (and anything a
/// relay serves) gets no bridge at all and can't leave the robot's address: the app reads its links from it, that's all.
/// </summary>
public sealed class H_MainForm : H_BarForm
{
    public const string AppHost = "app.hbetterbot.example";
    static readonly string AppRoot = $"https://{AppHost}/";
    const string EmptyPage = "about:blank";

    readonly H_App app;
    readonly bool devTools;
    readonly Panel updateStrip = new() { Dock = DockStyle.Top, BackColor = H_Colors.SurfaceHigh, Visible = false };
    readonly Panel body = new() { Dock = DockStyle.Fill, BackColor = H_Colors.Background };
    readonly Label updateText = new() { AutoSize = true, ForeColor = H_Colors.Text, BackColor = Color.Transparent };
    readonly H_BarButton[] updateButtons;
    readonly H_BarButton[] appUpdateButtons;
    readonly H_BarButton robotUpdateButton;
    string? stripApp, stripRobot;
    WebView2 robotView = new() { Dock = DockStyle.Fill, Visible = false, DefaultBackgroundColor = H_Colors.Background };
    WebView2 appView = new() { Dock = DockStyle.Fill, DefaultBackgroundColor = H_Colors.Background };

    // the robot page's own pages, none until it has loaded
    PageLinks links = PageLinks.None;
    bool signedIn;

    CoreWebView2Environment? env;
    bool appViewReady;
    string? pendingState;

    // over the robot's view while its next page loads: a view hidden meanwhile would show the old page's last picture first
    readonly Panel cover = new() { Dock = DockStyle.Fill, BackColor = H_Colors.Background, Visible = false };

    // the robot's view: open = it is the window's page (the cover hides it until the page is there), the address and the
    // session it was loaded with, the path the user was on last, and whether the document in it is being left
    readonly HashSet<string> robotOrigins = [];
    bool robotOpen;
    Uri? robotBase;
    string? pageToken;
    string robotPath = "";
    bool robotLeaving;
    ulong robotNavigation;

    bool fullScreen;
    bool fullByPage;
    bool updateReady;
    FormWindowState stateBeforeFull;
    Rectangle boundsBeforeFull;

    [DesignerSerializationVisibility(DesignerSerializationVisibility.Hidden)]
    public bool Quitting { get; set; }

    /// <summary>Both web views are up: from then on pages can be shown.</summary>
    public bool WebViewsReady { get; private set; }

    public H_MainForm(H_App app, H_AppSettings settings, bool devTools)
    {
        this.app = app;
        this.devTools = devTools;
        Text = "H Better Bot";
        Icon = H_Window.AppIcon();
        BackColor = H_Colors.Background;
        ForeColor = H_Colors.Text;
        Font = new Font("Segoe UI", 9.75f);
        AutoScaleMode = AutoScaleMode.Dpi;
        StartPosition = FormStartPosition.CenterScreen;
        Size = LogicalToDeviceUnits(new Size(1100, 760));
        MinimumSize = LogicalToDeviceUnits(new Size(420, 640));
        PlaceFromSettings(settings);

        var notes = new H_BarButton("What's new") { Filled = true };
        var now = new H_BarButton("Update now") { Filled = true };
        var later = new H_BarButton("Later") { Filled = true };
        notes.Click += (_, _) => app.ShowPage(H_Page.Updates);
        now.Click += (_, _) => app.InstallAppUpdate();
        later.Click += (_, _) => app.UpdateLater();
        // the robot's own update: opens the install page, which asks once more before anything is sent
        robotUpdateButton = new H_BarButton("Update the robot") { Filled = true, Shown = false };
        robotUpdateButton.Click += (_, _) => app.OpenRobotUpdate();
        appUpdateButtons = [now, notes];
        updateButtons = [later, now, notes, robotUpdateButton];
        updateStrip.Controls.AddRange([updateText, later, now, notes, robotUpdateButton]);
        updateStrip.Resize += (_, _) => LayoutUpdateStrip();

        body.Controls.Add(cover);
        PlaceWebViews();
        Controls.AddRange([body, updateStrip, Bar]);

        Bar.Phones.Click += (_, _) => app.ShowPage(H_Page.Phones);
        Bar.Setup.Click += (_, _) => app.ShowPage(H_Page.Setup);
        Bar.FullScreen.Click += (_, _) => SetFullScreen(true);
        Bar.LinkClicked += OpenLink;
        var menu = BuildMenu();
        Bar.Menu.Click += (_, _) => menu.Show(Bar.Menu, new Point(Bar.Menu.Width - menu.Width, Bar.Menu.Height));
        updateStrip.Height = LogicalToDeviceUnits(48);
    }

    void PlaceWebViews()
    {
        body.Controls.AddRange([robotView, appView]);
        robotView.KeyDown += RobotKeyDown;
        robotView.ZoomFactorChanged += (_, _) => ShowLinks();
    }

    ContextMenuStrip BuildMenu()
    {
        var menu = H_DarkMenuRenderer.Menu();
        var setUp = menu.Items.Add("Set up robot", null, (_, _) => app.ShowPage(H_Page.Setup));
        menu.Items.Add("Find another robot", null, (_, _) => app.FindAnotherRobot());
        var browser = menu.Items.Add(H_Window.ChromePath() != null ? "Open in Chrome" : "Open in browser", null, (_, _) => app.OpenInBrowser());
        var signOut = menu.Items.Add("Sign out", null, (_, _) => app.SignOut());
        menu.Items.Add(new ToolStripSeparator());

        // where the camera's pictures and videos go (the robot page's buttons): each row shows its folder, a click changes it
        var captures = new ToolStripMenuItem("Pictures and videos");
        captures.DropDown.Renderer = menu.Renderer;
        var pictures = captures.DropDownItems.Add("", null, (_, _) => app.PickCaptureFolder(true));
        var videos = captures.DropDownItems.Add("", null, (_, _) => app.PickCaptureFolder(false));
        captures.DropDownItems.Add(new ToolStripSeparator());
        var defaults = captures.DropDownItems.Add("Use the default folders", null, (_, _) => app.DefaultCaptureFolders());
        captures.DropDownOpening += (_, _) =>
        {
            pictures.Text = H_DarkMenuRenderer.Plain("Pictures: " + app.CaptureFolder(true));
            videos.Text = H_DarkMenuRenderer.Plain("Videos: " + app.CaptureFolder(false));
            defaults.Enabled = app.CaptureFolderPicked;
        };
        menu.Items.Add(captures);
        var withWindows = new ToolStripMenuItem("Start with Windows", null, (_, _) => app.SetStartWithWindows(!H_StartWithWindows.IsOn));
        menu.Items.Add(withWindows);
        menu.Items.Add("Check for updates", null, (_, _) => app.CheckForUpdatesByHand());
        menu.Items.Add("About", null, (_, _) => app.ShowPage(H_Page.Updates));
        menu.Items.Add(new ToolStripSeparator());
        menu.Items.Add("Quit", null, (_, _) => app.Quit());
        menu.Opening += (_, _) =>
        {
            withWindows.Checked = H_StartWithWindows.IsOn;
            setUp.Available = !Bar.Setup.Shown;
            browser.Available = signedIn;
            signOut.Available = signedIn;
        };
        return menu;
    }

    protected override void OnDpiChanged(DpiChangedEventArgs e)
    {
        base.OnDpiChanged(e);
        updateStrip.Height = LogicalToDeviceUnits(48);
        LayoutUpdateStrip();
    }

    protected override void OnResize(EventArgs e)
    {
        base.OnResize(e);
        ShowLinks();
    }

    /// <summary>The text on the left, the buttons that are there from the right edge on.</summary>
    void LayoutUpdateStrip()
    {
        var height = LogicalToDeviceUnits(34);
        updateText.Location = new Point(LogicalToDeviceUnits(16), (updateStrip.Height - updateText.Height) / 2);
        var x = updateStrip.Width - LogicalToDeviceUnits(8);
        foreach (var b in updateButtons.Where(b => b.Shown))
        {
            b.Bounds = new Rectangle(x - b.PreferredWidth, (updateStrip.Height - height) / 2, b.PreferredWidth, height);
            x = b.Left - LogicalToDeviceUnits(6);
        }
    }

    // ---------------------------------------------------------------- the robot page's own pages, as links in the bar

    sealed record PageLinks(IReadOnlyList<H_PageLink> Pages, string? Current)
    {
        public static readonly PageLinks None = new([], null);
    }

    /// <summary>
    /// The robot's page offers its links in window.hbbBar (web/src/lib/robot/windowsApp.ts) and changes its title with
    /// every page, so its title is when to look. It leaves its own bar out in this app.
    /// </summary>
    async void ReadLinks()
    {
        if (robotBase == null) return;
        try
        {
            var json = await robotView.CoreWebView2.ExecuteScriptAsync("window.hbbBar ? { pages: hbbBar.pages, current: hbbBar.current() } : null");
            links = JsonSerializer.Deserialize<PageLinks>(json, JsonSerializerOptions.Web) is { Pages: not null } offered ? offered : PageLinks.None;
        }
        catch (Exception e) when (e is COMException or InvalidOperationException or JsonException)
        {
            links = PageLinks.None;
        }
        ShowLinks();
    }

    /// <summary>Below 640 of the page's own pixels it shows the links itself, as tabs at the bottom.</summary>
    void ShowLinks()
    {
        var pagePixels = ClientSize.Width * 96.0 / DeviceDpi / robotView.ZoomFactor;
        var here = signedIn && pagePixels >= 640 ? links : PageLinks.None;
        Bar.SetLinks(here.Pages, robotOpen ? here.Current : null);
    }

    void OpenLink(string path)
    {
        if (!robotOpen) app.ShowPage(H_Page.Robot);
        if (!robotOpen || robotView.CoreWebView2 is not { } view) return;
        // a page still on its way can't be asked yet
        if (robotLeaving) ShowRobotPath(path.TrimStart('/'));
        else _ = view.ExecuteScriptAsync($"hbbBar.open({JsonSerializer.Serialize(path)})");
        robotView.Focus();
    }

    /// <summary>
    /// Starts both web views. Returns false when Microsoft's WebView2 runtime is missing; throws when it doesn't start
    /// (then <see cref="RenewWebViews"/> before another try).
    /// </summary>
    public async Task<bool> StartWebViewsAsync()
    {
        try
        {
            if (string.IsNullOrEmpty(CoreWebView2Environment.GetAvailableBrowserVersionString())) return false;
        }
        catch (WebView2RuntimeNotFoundException)
        {
            return false;
        }
        env = await CoreWebView2Environment.CreateAsync(null, Path.Combine(H_AppSettings.Folder, "WebView2"),
            new CoreWebView2EnvironmentOptions { ScrollBarStyle = CoreWebView2ScrollbarStyle.FluentOverlay }); // thin, over the page
        await appView.EnsureCoreWebView2Async(env);
        await robotView.EnsureCoreWebView2Async(env);

        var a = appView.CoreWebView2;
        Lock(a.Settings);
        a.Settings.IsWebMessageEnabled = true;
        a.AddWebResourceRequestedFilter(AppRoot + "*", CoreWebView2WebResourceContext.All);
        a.WebResourceRequested += ServeAppFile;
        a.NavigationStarting += (_, e) =>
        {
            if (e.Uri.StartsWith(AppRoot, StringComparison.Ordinal)) return;
            e.Cancel = true;
            H_Window.OpenOutside(e.Uri);
        };
        a.NewWindowRequested += (_, e) => { e.Handled = true; H_Window.OpenOutside(e.Uri); };
        a.WebMessageReceived += (_, e) =>
        {
            if (e.Source.StartsWith(AppRoot, StringComparison.Ordinal)) app.OnPageMessage(e.WebMessageAsJson);
        };
        a.NavigationCompleted += (_, _) =>
        {
            appViewReady = true;
            if (pendingState != null) a.PostWebMessageAsJson(pendingState);
            pendingState = null;
        };
        a.ProcessFailed += (_, e) => ViewFailed(a, e);
        a.Navigate(AppRoot + "index.html");

        var r = robotView.CoreWebView2;
        Lock(r.Settings);
        r.Settings.IsWebMessageEnabled = true; // for its update buttons and for Talk: H_App.OnRobotPageMessage
        r.Settings.UserAgent += $" H_BetterBotWindows/{H_Updater.Installed}";
        r.DocumentTitleChanged += (_, _) => ReadLinks();
        r.NavigationStarting += (_, e) =>
        {
            if (e.Uri == EmptyPage || IsRobotPage(e.Uri))
            {
                app.StopMicrophone(); // the page that asked for it is gone
                robotNavigation = e.NavigationId;
                return;
            }
            e.Cancel = true;
            H_Window.OpenOutside(e.Uri);
        };
        r.ContentLoading += (_, e) =>
        {
            if (e.NavigationId != robotNavigation) return;
            robotLeaving = false;
            if (e.IsErrorPage) robotBase = null; // Edge's own error page isn't shown
        };
        r.SourceChanged += (_, _) => RememberRobotPath(r.Source);
        r.WebResourceResponseReceived += (_, e) =>
        {
            if (!robotLeaving && RefusedSession(e)) app.RobotPageSignedOut();
        };
        r.NewWindowRequested += (_, e) => { e.Handled = true; H_Window.OpenOutside(e.Uri); };
        r.WebMessageReceived += (_, e) =>
        {
            if (!IsRobotPage(e.Source)) return;
            try { app.OnRobotPageMessage(e.TryGetWebMessageAsString()); }
            catch (ArgumentException) { } // not a word
        };
        // the camera's pictures and videos (the robot page names them "H Better Bot <date time>") go straight into
        // Pictures / Videos without a download bar; only the file name is taken, so the page can't pick the folder
        r.DownloadStarting += (_, e) =>
        {
            var name = Path.GetFileName(e.ResultFilePath);
            var ext = Path.GetExtension(name).ToLowerInvariant();
            if (!name.StartsWith("H Better Bot ", StringComparison.Ordinal) || ext is not (".jpg" or ".mp4" or ".webm")) return;
            var picture = ext == ".jpg";
            var folder = app.CaptureFolder(picture);
            try
            {
                Directory.CreateDirectory(folder);
            }
            catch (Exception ex) when (ex is IOException or UnauthorizedAccessException)
            {
                app.CaptureFailed(picture);
                e.Cancel = true;
                return;
            }
            var path = Path.Combine(folder, name);
            for (var n = 2; File.Exists(path); n++) path = Path.Combine(folder, $"{Path.GetFileNameWithoutExtension(name)} ({n}){ext}");
            e.ResultFilePath = path;
            e.Handled = true;
            var download = e.DownloadOperation;
            download.StateChanged += (_, _) =>
            {
                if (download.State == CoreWebView2DownloadState.Completed) app.CaptureSaved(path, picture);
                else if (download.State == CoreWebView2DownloadState.Interrupted) app.CaptureFailed(picture);
            };
        };
        // the page's own full screen (a video or the camera asking for it) fills the screen, not only this view;
        // its end leaves only a full screen the page started, not one the user asked for with F11
        r.ContainsFullScreenElementChanged += (_, _) =>
        {
            if (r.ContainsFullScreenElement && !fullScreen)
            {
                SetFullScreen(true);
                fullByPage = fullScreen;
            }
            else if (!r.ContainsFullScreenElement && fullByPage)
            {
                SetFullScreen(false);
            }
        };
        // the page is there from here on; its pictures and streams may take longer
        r.DOMContentLoaded += (_, e) => ShowLoadedRobot(r, e.NavigationId);
        r.NavigationCompleted += (_, e) =>
        {
            // another one took its place, maybe before this one had shown anything: that is no page that failed
            if (e.NavigationId != robotNavigation || robotLeaving) return;
            if (!e.IsSuccess && e.WebErrorStatus != CoreWebView2WebErrorStatus.OperationCanceled)
            {
                // the next ShowRobot loads it again, from the start page
                robotBase = null;
                robotPath = "";
                if (e.HttpStatusCode == 0) app.RobotPageFailed();
            }
            ReadLinks();
        };
        r.ProcessFailed += (_, e) => ViewFailed(r, e);
        WebViewsReady = true;
        return true;
    }

    /// <summary>
    /// The robot refused the page's session. A 401 for a wrong password is no such thing, and neither is one from a sign-in
    /// that stands in front of the user's relay (it marks its answers).
    /// </summary>
    bool RefusedSession(CoreWebView2WebResourceResponseReceivedEventArgs e) =>
        e.Response.StatusCode == 401 && robotBase != null && Uri.TryCreate(e.Request.Uri, UriKind.Absolute, out var at) &&
        new Uri(robotBase, "api/").IsBaseOf(at) && !at.AbsolutePath.EndsWith("/api/session/start", StringComparison.Ordinal) &&
        !e.Response.Headers.Contains("X-HWorks-Gate");

    /// <summary>Where the user is on the robot's page, to come back to after a new session. Its sign-in is no such place.</summary>
    void RememberRobotPath(string source)
    {
        if (robotBase == null || !Uri.TryCreate(source, UriKind.Absolute, out var at) || !robotBase.IsBaseOf(at)) return;
        var path = robotBase.MakeRelativeUri(at).ToString();
        if (path is not ("login" or "setup")) robotPath = path;
    }

    /// <summary>
    /// A page's own process ended: load it again. The browser process behind both views ended: a WebView2 can't come back
    /// from that, so both are made again. Other helper processes (the GPU one) restart by themselves.
    /// </summary>
    void ViewFailed(CoreWebView2 view, CoreWebView2ProcessFailedEventArgs e)
    {
        if (e.ProcessFailedKind == CoreWebView2ProcessFailedKind.BrowserProcessExited) BeginInvoke(app.WebViewsGone);
        else if (e.ProcessFailedKind is CoreWebView2ProcessFailedKind.RenderProcessExited or CoreWebView2ProcessFailedKind.RenderProcessUnresponsive) view.Reload();
    }

    /// <summary>Two new web views in place of the old ones, still to be started.</summary>
    public void RenewWebViews()
    {
        WebViewsReady = false;
        appViewReady = false;
        body.Controls.Remove(robotView);
        body.Controls.Remove(appView);
        robotView.Dispose();
        appView.Dispose();
        robotView = new() { Dock = DockStyle.Fill, Visible = false, DefaultBackgroundColor = H_Colors.Background };
        appView = new() { Dock = DockStyle.Fill, DefaultBackgroundColor = H_Colors.Background };
        PlaceWebViews();
        robotBase = null;
        pageToken = null;
    }

    void Lock(CoreWebView2Settings s)
    {
        s.AreDevToolsEnabled = devTools;
        s.AreDefaultContextMenusEnabled = true;
        s.AreBrowserAcceleratorKeysEnabled = devTools;
        s.IsStatusBarEnabled = false;
        s.IsZoomControlEnabled = true;
        s.IsPasswordAutosaveEnabled = false;
        s.IsGeneralAutofillEnabled = false;
        s.AreHostObjectsAllowed = false;
    }

    void ServeAppFile(object? sender, CoreWebView2WebResourceRequestedEventArgs e)
    {
        var path = new Uri(e.Request.Uri).AbsolutePath.TrimStart('/');
        if (path.Length == 0) path = "index.html";
        var stream = typeof(H_MainForm).Assembly.GetManifestResourceStream("wwwroot/" + path);
        if (stream == null)
        {
            e.Response = env!.CreateWebResourceResponse(null, 404, "Not Found", "");
            return;
        }
        var type = Path.GetExtension(path) switch
        {
            ".html" => "text/html; charset=utf-8",
            ".css" => "text/css; charset=utf-8",
            ".js" => "text/javascript; charset=utf-8",
            ".svg" => "image/svg+xml",
            ".png" => "image/png",
            _ => "application/octet-stream",
        };
        e.Response = env!.CreateWebResourceResponse(stream, 200, "OK",
            $"Content-Type: {type}\r\nCache-Control: no-store\r\n" +
            "Content-Security-Policy: default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'none'");
    }

    bool IsRobotPage(string address) => Uri.TryCreate(address, UriKind.Absolute, out var u) && robotOrigins.Contains(H_Endpoint.Origin(u));

    /// <summary>Gives the robot's page news of this app, while it is the page on screen.</summary>
    public void TellRobotPage(string json)
    {
        if (!robotOpen || robotLeaving || robotView.CoreWebView2 is not { } view) return;
        try
        {
            if (IsRobotPage(view.Source)) view.PostWebMessageAsJson(json);
        }
        catch (Exception e) when (e is COMException or InvalidOperationException) { } // the page asks again when it is back
    }

    /// <summary>Hands the whole page state to the app's own pages.</summary>
    public void PostState(string json)
    {
        if (appViewReady && appView.CoreWebView2 is { } view)
        {
            try
            {
                view.PostWebMessageAsJson(json);
                return;
            }
            // the page's process is going away; the state is sent again once the page is back
            catch (Exception e) when (e is COMException or InvalidOperationException) { }
        }
        pendingState = json;
    }

    public void ShowAppPage(H_Page page)
    {
        // full screen is for the robot; an app page needs the bar
        SetFullScreen(false);
        Bar.FullScreen.Shown = false;
        Bar.Phones.Active = page == H_Page.Phones;
        Bar.Setup.Active = page is H_Page.Setup or H_Page.Usb;
        appView.Visible = true;
        appView.BringToFront();
        robotOpen = false;
        robotView.Visible = false;
        ShowLinks();
    }

    /// <summary>
    /// Shows the robot's page, signed in with the app's session, so the password is typed once, here. The page is loaded
    /// only when it isn't there yet with this address and this session.
    /// </summary>
    public void ShowRobot(H_RobotClient robot)
    {
        Bar.Phones.Active = false;
        Bar.Setup.Active = false;
        Bar.FullScreen.Shown = true;
        robotOpen = true;
        var at = robot.Base ?? robot.Home;
        if (robotBase != at || pageToken != robot.Token) LoadRobot(robot, at);
        robotView.Visible = true;
        appView.Visible = false;
        ShowLinks();
    }

    /// <summary>
    /// The app's token goes into the page's own session cookie (and, through a relay, the relay key into the relay's
    /// cookie) before the page loads. The view stays covered meanwhile: the old page could still show its sign-in.
    /// </summary>
    void LoadRobot(H_RobotClient robot, Uri at)
    {
        robotOrigins.Clear();
        robotOrigins.Add(H_Endpoint.Origin(robot.Home));
        if (robot.Relay != null) robotOrigins.Add(H_Endpoint.Origin(robot.Relay.Base));

        var cookies = robotView.CoreWebView2.CookieManager;
        if (robot.Token != null)
        {
            var c = cookies.CreateCookie("hbb_session", robot.Token, at.Host, "/");
            c.IsHttpOnly = true;
            c.IsSecure = at.Scheme == "https";
            c.SameSite = CoreWebView2CookieSameSiteKind.Strict;
            cookies.AddOrUpdateCookie(c);
        }
        if (robot.ViaRelay)
        {
            var k = cookies.CreateCookie("robot_relay", robot.Relay!.Key, at.Host, "/");
            k.IsHttpOnly = true;
            k.IsSecure = true;
            k.SameSite = CoreWebView2CookieSameSiteKind.Lax;
            cookies.AddOrUpdateCookie(k);
        }
        robotBase = at;
        pageToken = robot.Token;
        cover.Visible = true;
        ShowRobotPath(robotPath);
    }

    /// <summary>Takes the cover off once the new page is on the screen, not only loaded.</summary>
    async void ShowLoadedRobot(CoreWebView2 view, ulong navigation)
    {
        if (robotBase == null || view.Source == EmptyPage) return;
        try
        {
            // ends with the page's second picture; a hidden view draws none until it is shown again
            await view.CallDevToolsProtocolMethodAsync("Runtime.evaluate",
                """{ "expression": "new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))", "awaitPromise": true }""");
        }
        catch (Exception e) when (e is COMException or InvalidOperationException) { } // another page took its place
        if (navigation != robotNavigation || robotLeaving || !cover.Visible) return;
        cover.Visible = false;
        if (robotOpen && ActiveForm == this && !robotView.ContainsFocus) robotView.Focus();
    }

    /// <summary>
    /// Takes the robot's page off the window and unloads it, before it shows its own sign-in or goes on asking with an old
    /// session. The next ShowRobot loads it again, at the same place.
    /// </summary>
    public void CoverRobot()
    {
        cover.Visible = true;
        robotBase = null;
        pageToken = null;
        robotLeaving = true;
        robotView.CoreWebView2?.Navigate(EmptyPage);
    }

    /// <summary>
    /// Forgets the robot page's cookies and unloads it (signed out, another robot picked, or a stranger's robot answers at
    /// home).
    /// </summary>
    public void ClearRobotSession()
    {
        robotView.CoreWebView2?.CookieManager.DeleteAllCookies();
        CoverRobot();
        robotPath = "";
        links = PageLinks.None;
        ShowLinks();
    }

    /// <summary>
    /// Borderless over the whole screen the window is on, taskbar included, with only the robot's page: the bars
    /// hide. The window's place from before comes back after, and is what gets saved meanwhile.
    /// </summary>
    public void SetFullScreen(bool on)
    {
        if (on == fullScreen || (on && !robotOpen)) return;
        fullScreen = on;
        fullByPage = false;
        SuspendLayout();
        if (on)
        {
            stateBeforeFull = WindowState;
            boundsBeforeFull = WindowState == FormWindowState.Normal ? Bounds : RestoreBounds;
            Bar.Visible = false;
            updateStrip.Visible = false;
            WindowState = FormWindowState.Normal;
            FormBorderStyle = FormBorderStyle.None;
            Bounds = Screen.FromControl(this).Bounds;
        }
        else
        {
            FormBorderStyle = FormBorderStyle.Sizable;
            Bounds = boundsBeforeFull;
            WindowState = stateBeforeFull;
            Bar.Visible = true;
            updateStrip.Visible = updateReady;
            // left with Esc or F11 while the page itself had gone full screen: let the page know too
            if (robotView.CoreWebView2?.ContainsFullScreenElement == true)
                _ = robotView.CoreWebView2.ExecuteScriptAsync("document.fullscreenElement && document.exitFullscreen()");
        }
        ResumeLayout();
        // Focus() on a web view that already has it makes the page blur and focus again, and the robot page disarms
        // driving on blur: only give it the keys when something else (the bar's button) took them
        if (robotView.Visible && !robotView.ContainsFocus) robotView.Focus();
        // nothing on the screen says how to leave; the camera's own full screen has a button for it (ContainsFullScreenElement)
        if (on && robotView.CoreWebView2 is { ContainsFullScreenElement: false } view)
            _ = view.ExecuteScriptAsync("window.hbbBar?.tell?.('Press Esc or F11 to leave full screen')");
    }

    // Keys typed inside the robot's page never pass the form: WebView2 raises them as the web view's own KeyDown
    // (F11 and Esc are always accelerator keys there). ProcessCmdKey below covers the bar's own buttons.
    void RobotKeyDown(object? sender, KeyEventArgs e)
    {
        if (e.KeyCode == Keys.F11 && e.Modifiers == Keys.None)
        {
            SetFullScreen(!fullScreen);
            e.Handled = true;
        }
        else if (e.KeyCode == Keys.Escape && fullScreen)
        {
            SetFullScreen(false);
            e.Handled = true;
        }
    }

    protected override bool ProcessCmdKey(ref Message msg, Keys keyData)
    {
        if (keyData == Keys.F11 && (fullScreen || robotOpen))
        {
            SetFullScreen(!fullScreen);
            return true;
        }
        if (keyData == Keys.Escape && fullScreen)
        {
            SetFullScreen(false);
            return true;
        }
        return base.ProcessCmdKey(ref msg, keyData);
    }

    /// <summary>Opens one of the robot page's own pages ("system" holds the connect code).</summary>
    public void ShowRobotPath(string path)
    {
        if (robotBase == null) return;
        robotLeaving = true;
        robotView.CoreWebView2.Navigate(new Uri(robotBase, path).AbsoluteUri);
    }

    /// <summary>The session the robot's page holds (the user signed in or set the password there), or null.</summary>
    public async Task<string?> PageTokenAsync(Uri at)
    {
        if (!WebViewsReady) return null;
        var cookies = await robotView.CoreWebView2.CookieManager.GetCookiesAsync(at.AbsoluteUri);
        return cookies.FirstOrDefault(c => c.Name == "hbb_session" && c.Value.Length > 0)?.Value;
    }

    /// <summary>The app uses the page's own session now, so the page needs no new load for it.</summary>
    public void PageHolds(string token) => pageToken = token;

    /// <summary>What the bar says about the robot. [known]: one is picked; [signedIn]: it answers and the app is signed in.</summary>
    public void SetRobot(string name, string state, Color color, bool known, bool signedIn)
    {
        this.signedIn = signedIn;
        // with a robot there, its page needs the room: Set up robot is in the menu then
        Bar.Setup.Shown = !known;
        Bar.SetRobot(name, state, color);
        ShowLinks();
    }

    /// <summary>The strip under the bar: this app's update first, else the robot's, else hidden.</summary>
    public void ShowUpdateStrip(string? appVersion, string? robotVersion)
    {
        if (appVersion == stripApp && robotVersion == stripRobot) return;
        stripApp = appVersion;
        stripRobot = robotVersion;
        updateReady = appVersion != null || robotVersion != null;
        if (appVersion != null) updateText.Text = $"H Better Bot {appVersion} is ready.";
        else if (robotVersion != null) updateText.Text = $"H Better Bot {robotVersion} is ready for the robot.";
        foreach (var b in appUpdateButtons) b.Shown = appVersion != null;
        robotUpdateButton.Shown = appVersion == null && robotVersion != null;
        updateStrip.Visible = updateReady && !fullScreen;
        LayoutUpdateStrip();
    }

    public void BringForward()
    {
        if (!Visible) Show();
        if (WindowState == FormWindowState.Minimized) WindowState = FormWindowState.Normal;
        Activate();
    }

    void PlaceFromSettings(H_AppSettings s)
    {
        if (s.WindowBounds is not [var x, var y, var w, var h]) return;
        var r = new Rectangle(x, y, Math.Max(w, MinimumSize.Width), Math.Max(h, MinimumSize.Height));
        if (!Screen.AllScreens.Any(sc => sc.WorkingArea.IntersectsWith(r))) return;
        StartPosition = FormStartPosition.Manual;
        Bounds = r;
        if (s.WindowMaximized) WindowState = FormWindowState.Maximized;
    }

    public void SaveBounds(H_AppSettings s)
    {
        var r = fullScreen ? boundsBeforeFull : WindowState == FormWindowState.Normal ? Bounds : RestoreBounds;
        s.WindowBounds = [r.X, r.Y, r.Width, r.Height];
        s.WindowMaximized = fullScreen ? stateBeforeFull == FormWindowState.Maximized : WindowState == FormWindowState.Maximized;
    }

    protected override void OnFormClosing(FormClosingEventArgs e)
    {
        // closing the window keeps the app next to the clock; Quit (tray or menu) really ends it
        if (!Quitting && e.CloseReason == CloseReason.UserClosing)
        {
            e.Cancel = true;
            SetFullScreen(false);
            Hide();
            app.WindowHidden();
            return;
        }
        app.StopMicrophone();
        base.OnFormClosing(e);
    }
}

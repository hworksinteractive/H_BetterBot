using System.Runtime.InteropServices;

namespace H_BetterBot;

/// <summary>
/// A window whose title bar is our own H_TitleBar. The frame stays Windows' own (its edges resize, it snaps, has its
/// shadow and the system menu); only the caption's height goes to the client area, and the bar says what is where in it.
/// </summary>
public abstract class H_BarForm : Form
{
    const int WM_NCCALCSIZE = 0x83, WM_NCHITTEST = 0x84, WM_NCMOUSEMOVE = 0xA0, WM_NCLBUTTONDOWN = 0xA1, WM_NCLBUTTONUP = 0xA2,
        WM_NCLBUTTONDBLCLK = 0xA3, WM_SYSCOMMAND = 0x112, WM_NCMOUSELEAVE = 0x2A2;
    const int HTCLIENT = 1, HTTOP = 12, HTTOPLEFT = 13, HTTOPRIGHT = 14;
    const int SM_CYSIZEFRAME = 33, SM_CXPADDEDBORDER = 92;
    const int SC_MINIMIZE = 0xF020, SC_MAXIMIZE = 0xF030, SC_CLOSE = 0xF060, SC_RESTORE = 0xF120;
    const int TME_LEAVE = 2, TME_NONCLIENT = 0x10, ABM_GETAUTOHIDEBAREX = 11;

    protected H_TitleBar Bar { get; } = new() { Dock = DockStyle.Top };

    // full screen has no frame at all
    bool HasFrame => FormBorderStyle == FormBorderStyle.Sizable;
    int FrameHeight => GetSystemMetricsForDpi(SM_CYSIZEFRAME, (uint)DeviceDpi) + GetSystemMetricsForDpi(SM_CXPADDEDBORDER, (uint)DeviceDpi);

    protected override void OnHandleCreated(EventArgs e)
    {
        base.OnHandleCreated(e);
        H_Window.DarkFrame(Handle);
    }

    protected override void OnActivated(EventArgs e)
    {
        base.OnActivated(e);
        Bar.WindowActive = true;
    }

    protected override void OnDeactivate(EventArgs e)
    {
        base.OnDeactivate(e);
        Bar.WindowActive = false;
    }

    protected override void OnResize(EventArgs e)
    {
        base.OnResize(e);
        Bar.WindowMaximized = WindowState == FormWindowState.Maximized;
    }

    protected override void WndProc(ref Message m)
    {
        if (!HasFrame)
        {
            base.WndProc(ref m);
            return;
        }
        var part = (H_BarPart)(int)(m.WParam & 0xFFFF);
        switch (m.Msg)
        {
            case WM_NCCALCSIZE:
                // both forms of the message begin with the rectangle that shrinks from the window to its client area
                var top = Marshal.ReadInt32(m.LParam, 4);
                base.WndProc(ref m);
                // a maximized window reaches over the screen's edges by its frame
                Marshal.WriteInt32(m.LParam, 4, IsZoomed(Handle) ? top + FrameHeight : top);
                if (IsZoomed(Handle)) LeaveRoomForHiddenTaskbar(m.LParam);
                return;
            case WM_NCHITTEST:
                base.WndProc(ref m);
                if (m.Result == HTCLIENT) m.Result = HitTest(PointToClient(new Point((short)(long)m.LParam, (short)((long)m.LParam >> 16))));
                return;
            case WM_NCMOUSEMOVE:
                Bar.Hover(part);
                var track = new TRACKMOUSEEVENT { cbSize = Marshal.SizeOf<TRACKMOUSEEVENT>(), dwFlags = TME_LEAVE | TME_NONCLIENT, hwndTrack = Handle };
                TrackMouseEvent(ref track);
                break;
            case WM_NCMOUSELEAVE:
                Bar.Hover(H_BarPart.Bar);
                break;
            // Windows would draw its old caption buttons while it follows the press: the bar's own are pressed here
            case WM_NCLBUTTONDOWN or WM_NCLBUTTONDBLCLK when H_TitleBar.IsWindowButton(part):
                Bar.Press(part);
                return;
            case WM_NCLBUTTONUP when H_TitleBar.IsWindowButton(part):
                if (Bar.Release(part)) PostMessage(Handle, WM_SYSCOMMAND, part switch
                {
                    H_BarPart.Minimize => SC_MINIMIZE,
                    H_BarPart.Maximize => IsZoomed(Handle) ? SC_RESTORE : SC_MAXIMIZE,
                    _ => SC_CLOSE,
                }, 0);
                return;
        }
        base.WndProc(ref m);
    }

    int HitTest(Point p)
    {
        var edge = FrameHeight;
        if (!IsZoomed(Handle) && p.Y < edge) return p.X < edge ? HTTOPLEFT : p.X >= ClientSize.Width - edge ? HTTOPRIGHT : HTTOP;
        return Bar.Visible && p.Y < Bar.Bottom ? (int)Bar.PartAt(p) : HTCLIENT;
    }

    /// <summary>
    /// A taskbar that hides itself comes back when the mouse reaches its edge of the screen, and Windows takes a window
    /// over the whole screen for full screen: a maximized one gives up two pixels at that edge.
    /// </summary>
    void LeaveRoomForHiddenTaskbar(IntPtr rect)
    {
        var screen = Screen.FromHandle(Handle).Bounds;
        // left, top, right, bottom: the order of the edges and of the rectangle's four numbers
        for (var edge = 0; edge < 4; edge++)
        {
            var ask = new APPBARDATA { cbSize = Marshal.SizeOf<APPBARDATA>(), uEdge = edge, left = screen.Left, top = screen.Top, right = screen.Right, bottom = screen.Bottom };
            if (SHAppBarMessage(ABM_GETAUTOHIDEBAREX, ref ask) != 0) Marshal.WriteInt32(rect, edge * 4, Marshal.ReadInt32(rect, edge * 4) + (edge < 2 ? 2 : -2));
        }
    }

    [StructLayout(LayoutKind.Sequential)]
    struct TRACKMOUSEEVENT
    {
        public int cbSize, dwFlags;
        public IntPtr hwndTrack;
        public int dwHoverTime;
    }

    [StructLayout(LayoutKind.Sequential)]
    struct APPBARDATA
    {
        public int cbSize;
        public IntPtr hWnd;
        public int uCallbackMessage, uEdge, left, top, right, bottom;
        public IntPtr lParam;
    }

    [DllImport("user32.dll")] static extern bool IsZoomed(IntPtr hwnd);
    [DllImport("user32.dll")] static extern int GetSystemMetricsForDpi(int index, uint dpi);
    [DllImport("user32.dll")] static extern bool TrackMouseEvent(ref TRACKMOUSEEVENT track);
    [DllImport("user32.dll")] static extern bool PostMessage(IntPtr hwnd, int message, nint wParam, nint lParam);
    [DllImport("shell32.dll")] static extern nint SHAppBarMessage(int message, ref APPBARDATA data);
}

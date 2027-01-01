using System.Net;
using System.Net.NetworkInformation;
using System.Net.Sockets;

namespace H_BetterBot;

/// <summary>A robot that answered on the home network.</summary>
public sealed record H_FoundRobot(string Address, string Version, bool NeedsPassword, string? Id);

/// <summary>
/// Finds robots by asking every address of this PC's local /24 networks for the robot's public status
/// (GET /api/robot). Works where multicast is blocked; takes a couple of seconds.
/// </summary>
public static class H_RobotFinder
{
    // most addresses have nobody: a short connect keeps the sweep short, a robot still gets its time to answer
    static readonly HttpClient Http = new(new SocketsHttpHandler { ConnectTimeout = TimeSpan.FromMilliseconds(700), UseCookies = false, AllowAutoRedirect = false });

    public static async Task<List<H_FoundRobot>> ScanAsync(IProgress<double>? progress = null)
    {
        var hosts = LocalNetworks().SelectMany(HostsAround).Distinct().ToList();
        using var gate = new SemaphoreSlim(64);
        var done = 0;
        var tasks = hosts.Select(async ip =>
        {
            await gate.WaitAsync();
            try { return await ProbeAsync(new Uri($"http://{ip}:{H_Endpoint.DefaultPort}")); }
            finally
            {
                gate.Release();
                progress?.Report((double)Interlocked.Increment(ref done) / hosts.Count);
            }
        });
        var found = (await Task.WhenAll(tasks)).OfType<H_FoundRobot>();
        return found.OrderBy(r => r.Address, StringComparer.Ordinal).ToList();
    }

    /// <summary>The robot at [address], or null when nobody or something else answers there.</summary>
    public static async Task<H_FoundRobot?> ProbeAsync(Uri address)
    {
        var (robot, _) = await H_RobotStatus.ReadAsync(Http, address, TimeSpan.FromSeconds(2.5));
        return robot == null ? null : new H_FoundRobot(H_Endpoint.Origin(address), robot.Version, robot.NeedsPassword, robot.RobotId);
    }

    /// <summary>This PC's IPv4 addresses on running Wi-Fi or Ethernet adapters.</summary>
    static IEnumerable<IPAddress> LocalNetworks()
    {
        try
        {
            return NetworkInterface.GetAllNetworkInterfaces()
                .Where(n => n.OperationalStatus == OperationalStatus.Up &&
                            n.NetworkInterfaceType is NetworkInterfaceType.Ethernet or NetworkInterfaceType.Wireless80211 &&
                            (!IsVirtual(n) || HasGateway(n)))
                .SelectMany(n => n.GetIPProperties().UnicastAddresses)
                .Where(a => a.Address.AddressFamily == AddressFamily.InterNetwork && !IPAddress.IsLoopback(a.Address))
                .Select(a => a.Address).ToList();
        }
        catch (NetworkInformationException) { return []; }
    }

    static bool IsVirtual(NetworkInterface n) =>
        n.Description.Contains("Virtual", StringComparison.OrdinalIgnoreCase) || n.Description.Contains("Hyper-V", StringComparison.OrdinalIgnoreCase);

    /// <summary>With a Hyper-V external switch the PC's home address sits on a virtual adapter; only that one leads to a router.</summary>
    static bool HasGateway(NetworkInterface n) =>
        n.GetIPProperties().GatewayAddresses.Any(g => g.Address.AddressFamily == AddressFamily.InterNetwork && !g.Address.Equals(IPAddress.Any));

    static IEnumerable<string> HostsAround(IPAddress own)
    {
        var b = own.GetAddressBytes();
        for (var i = 1; i < 255; i++)
            if (i != b[3]) yield return $"{b[0]}.{b[1]}.{b[2]}.{i}";
    }
}

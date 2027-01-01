package tool;

import java.net.URL;

final class Index {
    int keyOf(URL url) {
        String protocol = url.getProtocol();
        int key = (protocol != null) ? protocol.hashCode() : 0;
        key = 31 * key + url.hashCode();
        return key;
    }
}

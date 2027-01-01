package tool;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.OutputStream;

public class Export {
    public static void main(String[] args) throws IOException {
        File output = new File(args[0]);
        try (OutputStream out = new FileOutputStream(output)) {
            new Packer().writeTo(out);
        }
    }
}

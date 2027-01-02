package tool;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.OutputStream;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class Export {
    @PostMapping("/export")
    public void export(@RequestParam String name) throws IOException {
        File output = new File(name);
        try (OutputStream out = new FileOutputStream(output)) {
            new Packer().writeTo(out);
        }
    }
}

#include <errno.h>
#include <stdio.h>
#include <sys/socket.h>
#include <unistd.h>

// Receive a replacement Unix socket from the launcher. Normal chat traffic
// stays on the direct socket without a relay or a second copy of the stream.
static inline int reconnectChat(int control) {
    char request = 'R';
    if (write(control, &request, 1) != 1) return -1;
    struct iovec data = { &request, 1 };
    union { struct cmsghdr header; char bytes[CMSG_SPACE(sizeof(int))]; } ancillary;
    struct msghdr msg = {0};
    msg.msg_iov = &data;
    msg.msg_iovlen = 1;
    msg.msg_control = ancillary.bytes;
    msg.msg_controllen = sizeof(ancillary.bytes);
    ssize_t count;
    do {
        count = recvmsg(control, &msg, 0);
    } while (count < 0 && errno == EINTR);
    if (count != 1 || (msg.msg_flags & MSG_CTRUNC)) return -1;
    struct cmsghdr *header = CMSG_FIRSTHDR(&msg);
    if (!header || header->cmsg_level != SOL_SOCKET || header->cmsg_type != SCM_RIGHTS ||
        header->cmsg_len != CMSG_LEN(sizeof(int))) return -1;
    int fd;
    __builtin_memcpy(&fd, CMSG_DATA(header), sizeof(fd));
    if (dup2(fd, STDIN_FILENO) < 0 || dup2(fd, STDOUT_FILENO) < 0) {
        close(fd);
        return -1;
    }
    close(fd);
    clearerr(stdin);
    return 0;
}

typedef struct {
 int status, width, height;
 double time, duration;
} movie_info;
void *movie_open(const char *url);
void movie_free(void *movie);
void movie_play(void *movie, int play);
void movie_seek(void *movie,double seconds);
void movie_mute(void *movie,int muted);
movie_info movie_read(void *movie);
int movie_copy(void *movie, unsigned char *pixels, int w, int h);
